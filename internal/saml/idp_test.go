package saml

import (
	"bytes"
	"compress/flate"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"math/big"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"
)

// idp is an identity provider whose answers say what the test wants.
type idp struct {
	t        *testing.T
	key      crypto.Signer
	cert     []byte
	entityID string
}

func newIDP(t *testing.T) *idp {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return &idp{t: t, key: key, cert: newCertificate(t, key, time.Now().Add(time.Hour)), entityID: "https://idp.test/entity"}
}

func newECDSA(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func newCertificate(t *testing.T, key crypto.Signer, until time.Time) []byte {
	t.Helper()
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "idp.test"}, NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: until}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// metadata describes the provider with these certificates.
func (i *idp) metadata(signInURL string, certs ...[]byte) string {
	var keys strings.Builder
	for _, cert := range certs {
		fmt.Fprintf(&keys, `<KeyDescriptor use="signing"><ds:KeyInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#"><ds:X509Data><ds:X509Certificate>%s</ds:X509Certificate></ds:X509Data></ds:KeyInfo></KeyDescriptor>`,
			base64.StdEncoding.EncodeToString(cert))
	}
	return fmt.Sprintf(`<?xml version="1.0"?>
<EntityDescriptor xmlns="urn:oasis:names:tc:SAML:2.0:metadata" entityID="%s"><!-- made up -->
<IDPSSODescriptor protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol">%s
<SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" Location="https://idp.test/post"/>
<SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="%s"/>
</IDPSSODescriptor></EntityDescriptor>`, i.entityID, keys.String(), signInURL)
}

// answer is what a response says. The zero value of a field leaves it out.
type answer struct {
	request, destination, recipient, audience, issuer, responseIssuer string
	status, version, id                                               string
	nameID, format, qualifiers                                        string
	issued, notBefore, notOnOrAfter, confirmedUntil                   time.Time
	attributes                                                        [][2]string
	// conditions, session and more are added as they are.
	conditions, session, more string
	// sign says which elements are signed: Assertion, Response or both. The inner one is
	// signed first.
	sign   []string
	method string
	// noCertificate leaves the certificate out of the signature.
	noCertificate bool
}

// good is an answer that is accepted.
func (i *idp) good(p *Provider, request string) answer {
	now := time.Now()
	return answer{
		request: request, destination: p.acsURL.String(), recipient: p.acsURL.String(), audience: p.entityID, issuer: i.entityID, responseIssuer: i.entityID,
		status: statusSuccess, version: "2.0", id: "assertion-1", nameID: "ada", format: "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent",
		issued: now, notBefore: now.Add(-time.Minute), notOnOrAfter: now.Add(5 * time.Minute), confirmedUntil: now.Add(5 * time.Minute),
		attributes: [][2]string{{"email", "ada@example.com"}, {"name", "Ada"}}, sign: []string{"Assertion"},
	}
}

func (a answer) xml() string {
	attribute := func(name, value string) string {
		if value == "" {
			return ""
		}
		return fmt.Sprintf(` %s="%s"`, name, value)
	}
	at := func(name string, t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return attribute(name, t.UTC().Format("2006-01-02T15:04:05.000Z"))
	}
	var attributes strings.Builder
	for _, pair := range a.attributes {
		fmt.Fprintf(&attributes, `<saml:Attribute Name="%s"><saml:AttributeValue>%s</saml:AttributeValue></saml:Attribute>`, pair[0], pair[1])
	}
	audience := ""
	if a.audience != "" {
		audience = "<saml:AudienceRestriction><saml:Audience>" + a.audience + "</saml:Audience></saml:AudienceRestriction>"
	}
	issuer := ""
	if a.responseIssuer != "" {
		issuer = "<saml:Issuer>" + a.responseIssuer + "</saml:Issuer>"
	}
	return `<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="response-1"` +
		attribute("Version", a.version) + at("IssueInstant", a.issued) + attribute("Destination", a.destination) + attribute("InResponseTo", a.request) + `>` + issuer +
		`<samlp:Status><samlp:StatusCode Value="` + a.status + `"/></samlp:Status>` +
		`<saml:Assertion` + attribute("ID", a.id) + attribute("Version", a.version) + at("IssueInstant", a.issued) + `><saml:Issuer>` + a.issuer + `</saml:Issuer>` +
		`<saml:Subject><saml:NameID` + attribute("Format", a.format) + a.qualifiers + `>` + a.nameID + `</saml:NameID>` +
		`<saml:SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer"><saml:SubjectConfirmationData` + attribute("InResponseTo", a.request) +
		attribute("Recipient", a.recipient) + at("NotOnOrAfter", a.confirmedUntil) + `/></saml:SubjectConfirmation></saml:Subject>` +
		`<saml:Conditions` + at("NotBefore", a.notBefore) + at("NotOnOrAfter", a.notOnOrAfter) + `>` + audience + a.conditions + `</saml:Conditions>` +
		`<saml:AuthnStatement` + at("AuthnInstant", a.issued) + a.session + `><saml:AuthnContext><saml:AuthnContextClassRef>urn:oasis:names:tc:SAML:2.0:ac:classes:Password</saml:AuthnContextClassRef></saml:AuthnContext></saml:AuthnStatement>` +
		`<saml:AttributeStatement>` + attributes.String() + `</saml:AttributeStatement>` + a.more + `</saml:Assertion></samlp:Response>`
}

// respond makes the document, with its signatures.
func (i *idp) respond(a answer) string {
	i.t.Helper()
	document := a.xml()
	for _, name := range a.sign {
		document = i.sign(document, name, a.method, a.noCertificate)
	}
	return document
}

// sign signs the first element with this local name.
func (i *idp) sign(document, name, method string, noCertificate bool) string {
	i.t.Helper()
	tree := etree.NewDocument()
	if err := tree.ReadFromString(document); err != nil {
		i.t.Fatal(err)
	}
	element := tree.Root()
	if name != "Response" {
		element = tree.FindElement("//" + name)
	}
	context, err := dsig.NewSigningContext(i.key, [][]byte{i.cert})
	if err != nil {
		i.t.Fatal(err)
	}
	context.Canonicalizer = dsig.MakeC14N10ExclusiveCanonicalizerWithPrefixList("")
	if method == "" {
		method = dsig.RSASHA256SignatureMethod
	}
	if err := context.SetSignatureMethod(method); err != nil {
		i.t.Fatal(err)
	}
	// The assertion inherits its namespaces, which the signature has to see.
	alone := element.Copy()
	for _, declared := range tree.Root().Attr {
		if declared.Space == "xmlns" && alone.SelectAttr(declared.FullKey()) == nil {
			alone.CreateAttr(declared.FullKey(), declared.Value)
		}
	}
	signature, err := context.ConstructSignature(alone, true)
	if err != nil {
		i.t.Fatal(err)
	}
	if noCertificate {
		signature.RemoveChild(signature.SelectElement("KeyInfo"))
	}
	element.InsertChildAt(1, signature) // After the issuer.
	signed, err := tree.WriteToString()
	if err != nil {
		i.t.Fatal(err)
	}
	return signed
}

func encode(document string) string { return base64.StdEncoding.EncodeToString([]byte(document)) }

// asked reads the request that Plotgres sends to the provider.
func asked(t *testing.T, address string) (request struct {
	ID          string `xml:",attr"`
	Destination string `xml:",attr"`
	ACS         string `xml:"AssertionConsumerServiceURL,attr"`
	Issuer      string `xml:"Issuer"`
	Policy      *struct {
		Format string `xml:",attr"`
	} `xml:"NameIDPolicy"`
}, state string) {
	t.Helper()
	parsed, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	compressed, err := base64.StdEncoding.DecodeString(parsed.Query().Get("SAMLRequest"))
	if err != nil {
		t.Fatal(err)
	}
	document, err := io.ReadAll(flate.NewReader(bytes.NewReader(compressed)))
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(document, &request); err != nil {
		t.Fatal(err)
	}
	return request, parsed.Query().Get("RelayState")
}
