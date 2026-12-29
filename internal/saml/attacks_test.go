package saml

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	dsig "github.com/russellhaering/goxmldsig"

	"github.com/Sealos/plotgres/internal/address/addresstest"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/signin"
)

// home is where Plotgres is.
var home = addresstest.At("http://plotgres.test")

// newService returns a service without a database, whose provider has these certificates.
func newService(t *testing.T, i *idp, change func(*config.SAMLProvider), certs ...[]byte) *Service {
	t.Helper()
	path := filepath.Join(t.TempDir(), "metadata.xml")
	if len(certs) == 0 {
		certs = [][]byte{i.cert}
	}
	if err := os.WriteFile(path, []byte(i.metadata("https://idp.test/sign-in", certs...)), 0o600); err != nil {
		t.Fatal(err)
	}
	configured := &config.SAMLProvider{MetadataFile: path, Name: "Test", EmailAttribute: "email", NameAttribute: "name", AllowedDomains: []string{"example.com"}}
	if change != nil {
		change(configured)
	}
	logger := slog.New(slog.DiscardHandler)
	provider, err := NewProvider(configured, logger, nil, pgdial.NewDialer(nil, nil), home)
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	provider.Load(t.Context())
	s := New(nil, nil, logger, nil, home, provider)
	var (
		mu   sync.Mutex
		used = map[string]bool{}
	)
	s.remember = func(_ context.Context, request string) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		first := !used[request]
		used[request] = true
		return first, nil
	}
	return s
}

func newFlow() signin.Flow {
	f := signin.Flow{}
	f.Prepare(config.SAML)
	return f
}

// evil is the document with another person in it.
func evil(assertion string) string {
	return strings.NewReplacer(">ada<", ">mallory<", "ada@example.com", "admin@example.com", "assertion-1", "assertion-2").Replace(assertion)
}

var (
	wholeAssertion = regexp.MustCompile(`(?s)<saml:Assertion.*</saml:Assertion>`)
	wholeSignature = regexp.MustCompile(`(?s)<ds:Signature.*</ds:Signature>`)
)

func TestGoodAnswers(t *testing.T) {
	i := newIDP(t)
	s := newService(t, i, nil)
	for name, change := range map[string]func(*answer){
		"a signed assertion":              func(*answer) {},
		"a signed response":               func(a *answer) { a.sign = []string{"Response"} },
		"both signed":                     func(a *answer) { a.sign = []string{"Assertion", "Response"} },
		"SHA-512":                         func(a *answer) { a.method = dsig.RSASHA512SignatureMethod },
		"no certificate in the signature": func(a *answer) { a.noCertificate = true },
		"no issuer of the response":       func(a *answer) { a.responseIssuer = "" },
		"a clock that is a bit ahead":     func(a *answer) { a.notBefore = time.Now().Add(2 * time.Minute) },
		"a clock that is a bit behind": func(a *answer) {
			a.notOnOrAfter = time.Now().Add(-2 * time.Minute)
			a.confirmedUntil = a.notOnOrAfter
		},
		"the names of the provider and of Plotgres": func(a *answer) {
			a.qualifiers = fmt.Sprintf(` NameQualifier="%s" SPNameQualifier="%s"`, i.entityID, s.provider.entityID)
		},
		"roles as Keycloak sends them": func(a *answer) {
			a.attributes = append(a.attributes, [2]string{"Role", "a"}, [2]string{"Role", "b"})
		},
		"400 groups": func(a *answer) {
			a.more = "<saml:AttributeStatement><saml:Attribute Name=\"groups\">" + strings.Repeat("<saml:AttributeValue>a group with a name</saml:AttributeValue>", 400) + "</saml:Attribute></saml:AttributeStatement>"
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFlow()
			a := i.good(s.provider, requestID(f))
			change(&a)
			person, err := s.identify(t.Context(), f, encode(i.respond(a)))
			want := auth.Person{Issuer: "saml:" + i.entityID, Subject: "persistent ada", Email: "ada@example.com", Domain: "example.com", MayConnect: true, Name: "Ada", ProviderID: config.SAML}
			if err != nil || person != want {
				t.Fatalf("got %+v, %v", person, err)
			}
		})
	}
}

func TestAnswersThatSayTheWrongThing(t *testing.T) {
	i := newIDP(t)
	s := newService(t, i, nil)
	long := func(sign time.Duration) time.Time { return time.Now().Add(sign * time.Hour) }
	for name, test := range map[string]struct {
		change func(*answer)
		want   string
	}{
		"another issuer":                 {func(a *answer) { a.issuer, a.responseIssuer = "https://other.test", "" }, "issuer is not"},
		"another issuer of the response": {func(a *answer) { a.responseIssuer = "https://other.test" }, "Issuer does not match"},
		"another audience":               {func(a *answer) { a.audience = "https://other.test" }, "Audience"},
		"no audience":                    {func(a *answer) { a.audience = "" }, "AudienceRestriction"},
		"two audiences, one is another": {func(a *answer) {
			a.conditions = "<saml:AudienceRestriction><saml:Audience>x</saml:Audience></saml:AudienceRestriction>"
		}, "Audience"},
		"another recipient":               {func(a *answer) { a.recipient = "https://other.test/acs" }, "Recipient"},
		"no recipient":                    {func(a *answer) { a.recipient = "" }, "Recipient"},
		"another destination":             {func(a *answer) { a.destination = "https://other.test/acs" }, "Destination"},
		"a signed one for no destination": {func(a *answer) { a.destination, a.sign = "", []string{"Response"} }, "Destination"},
		"another request":                 {func(a *answer) { a.request = "plotgres-other" }, "InResponseTo"},
		"no request":                      {func(a *answer) { a.request = "" }, "InResponseTo"},
		"expired":                         {func(a *answer) { a.notOnOrAfter = long(-1) }, "expired"},
		"expired confirmation":            {func(a *answer) { a.confirmedUntil = long(-1) }, "expired"},
		"no end":                          {func(a *answer) { a.confirmedUntil = time.Time{} }, "expired"},
		"not valid yet":                   {func(a *answer) { a.notBefore = long(1) }, "not yet valid"},
		"issued long ago":                 {func(a *answer) { a.issued = long(-1) }, "expired"},
		"issued in the future":            {func(a *answer) { a.issued = long(1) }, "future"},
		"an ended session":                {func(a *answer) { a.session = ` SessionNotOnOrAfter="2020-01-01T00:00:00Z"` }, "session at the provider has ended"},
		"SAML 1.1":                        {func(a *answer) { a.version = "1.1" }, "Version"},
		"a condition that is not known":   {func(a *answer) { a.conditions = `<x:Weekday xmlns:x="urn:x">Monday</x:Weekday>` }, "unrecognised conditions"},
		"no ID":                           {func(a *answer) { a.id, a.sign = "", []string{"Response"} }, "no ID"},
		"the same attribute twice":        {func(a *answer) { a.attributes = append(a.attributes, [2]string{"email", "admin@example.com"}) }, "several values"},
		"two emails": {func(a *answer) {
			a.attributes[0][1] = "ada@example.com</saml:AttributeValue><saml:AttributeValue>admin@example.com"
		}, "several values"},
		"another domain":                     {func(a *answer) { a.attributes[0][1] = "ada@other.test" }, "not in the list"},
		"no email":                           {func(a *answer) { a.attributes = a.attributes[1:] }, `no attribute "email"`},
		"an email that is not verified":      {func(a *answer) { a.attributes = append(a.attributes, [2]string{"email_verified", "false"}) }, "does not say that the email is verified"},
		"a transient NameID":                 {func(a *answer) { a.format = "urn:oasis:names:tc:SAML:2.0:nameid-format:transient" }, "transient"},
		"an email as the NameID":             {func(a *answer) { a.format = "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress" }, "given to someone else"},
		"a NameID of no format":              {func(a *answer) { a.format = "" }, "given to someone else"},
		"an email that is called persistent": {func(a *answer) { a.nameID = "ada@example.com" }, "looks like an email"},
		"an empty NameID":                    {func(a *answer) { a.nameID = "" }, "no NameID"},
		"a NameID with a space":              {func(a *answer) { a.nameID = "ada " }, "spaces"},
		"a long NameID":                      {func(a *answer) { a.nameID = strings.Repeat("a", 256) }, "too long"},
		"a NameID of another provider":       {func(a *answer) { a.qualifiers = ` NameQualifier="https://other.test"` }, "another provider"},
		"a NameID of another application":    {func(a *answer) { a.qualifiers = ` SPNameQualifier="https://other.test"` }, "another application"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFlow()
			a := i.good(s.provider, requestID(f))
			test.change(&a)
			refused(t, s, f, i.respond(a), test.want)
		})
	}
}

func refused(t *testing.T, s *Service, f signin.Flow, document, want string) {
	t.Helper()
	person, err := s.identify(t.Context(), f, encode(document))
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %+v, %v, want an error with %q", person, err, want)
	}
	if !errors.Is(err, auth.ErrNotConfirmed) && !errors.Is(err, auth.ErrNotAllowed) {
		t.Errorf("the error %v is not one for people", err)
	}
}

func TestStatusOfTheProvider(t *testing.T) {
	i := newIDP(t)
	s := newService(t, i, nil)
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(logs, nil))
	s.flows = signin.NewFlows(nil, logger, nil, home)
	const status = "urn:oasis:names:tc:SAML:2.0:status:"
	for name, test := range map[string]struct {
		codes []string
		want  error
		level string
	}{
		"not signed in there": {[]string{"Responder", "AuthnFailed"}, signin.ErrCancelled, "INFO"},
		"not allowed there":   {[]string{"Requester", "RequestDenied"}, signin.ErrCancelled, "INFO"},
		"another format":      {[]string{"Requester", "InvalidNameIDPolicy"}, errRefused, "WARN"},
		"no reason":           {[]string{"Responder"}, errRefused, "WARN"},
		"another version":     {[]string{"VersionMismatch"}, errRefused, "WARN"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFlow()
			a := i.good(s.provider, requestID(f))
			a.status = status + test.codes[0]
			document := a.xml()
			if len(test.codes) > 1 {
				document = strings.Replace(document, a.status+`"/>`, a.status+`"><samlp:StatusCode Value="`+status+test.codes[1]+`"/></samlp:StatusCode>`, 1)
			}
			// A failure with an assertion is still a failure.
			for _, document := range []string{wholeAssertion.ReplaceAllString(document, ""), i.sign(document, "Assertion", "", false)} {
				logs.Reset()
				_, err := s.identify(t.Context(), f, encode(document))
				if told := s.flows.Explain(httptest.NewRequest(http.MethodPost, "/", nil), config.SAML, err); !errors.Is(told, test.want) {
					t.Errorf("people are told %v, want %v", told, test.want)
				}
				if !strings.Contains(logs.String(), `"level":"`+test.level+`"`) || strings.Count(logs.String(), "\n") != 1 {
					t.Errorf("the log is %s, want the level %s", logs, test.level)
				}
				for _, code := range test.codes {
					if !strings.Contains(logs.String(), status+code) {
						t.Errorf("the log is %s, without %s", logs, code)
					}
				}
			}
		})
	}
	f := newFlow()
	refused(t, s, f, wholeAssertion.ReplaceAllString(i.good(s.provider, requestID(f)).xml(), ""), "no assertion")
}

func TestReplay(t *testing.T) {
	i := newIDP(t)
	s := newService(t, i, nil)
	f := newFlow()
	document := i.respond(i.good(s.provider, requestID(f)))
	if _, err := s.identify(t.Context(), f, encode(document)); err != nil {
		t.Fatal(err)
	}
	refused(t, s, f, document, "already been used")
	// Another assertion for the same request is no better.
	a := i.good(s.provider, requestID(f))
	a.id = "assertion-9"
	refused(t, s, f, i.respond(a), "already been used")
	refused(t, s, newFlow(), document, "InResponseTo")
	// If it cannot be remembered, nobody gets in.
	s.remember = func(context.Context, string) (bool, error) { return false, errors.New("the database is away") }
	f = newFlow()
	if _, err := s.identify(t.Context(), f, encode(i.respond(i.good(s.provider, requestID(f))))); err == nil || errors.Is(err, auth.ErrNotConfirmed) {
		t.Errorf("got %v", err)
	}
}

func TestSignatures(t *testing.T) {
	i, other := newIDP(t), newIDP(t)
	s := newService(t, i, nil)
	f := newFlow()
	good := i.good(s.provider, requestID(f))
	signed := i.respond(good)
	unsigned := good
	unsigned.sign = nil
	oldCertificate := *i
	oldCertificate.cert = newCertificate(t, i.key, time.Now().Add(-time.Hour))
	expired := newService(t, i, nil, oldCertificate.cert)
	withCertificateOf := func(document string, cert []byte) string {
		return regexp.MustCompile(`(<ds:X509Certificate>)[^<]*`).ReplaceAllString(document, "${1}"+base64.StdEncoding.EncodeToString(cert))
	}
	reference := regexp.MustCompile(`(?s)<ds:Reference.*</ds:Reference>`)
	for name, test := range map[string]struct {
		s              *Service
		document, want string
	}{
		"none":                                {s, i.respond(unsigned), "signature"},
		"of a stranger":                       {s, other.respond(good), "not verify certificate"},
		"of a stranger with our certificate":  {s, withCertificateOf(other.respond(good), i.cert), "verification error"},
		"of a stranger without a certificate": {s, wholeKeyInfo.ReplaceAllString(other.respond(good), ""), "verification error"},
		"with an expired certificate":         {expired, oldCertificate.respond(good), "not valid at this time"},
		"of another text":                     {s, strings.Replace(signed, ">ada<", ">mallory<", 1), "could not be verified"},
		"of another email":                    {s, strings.Replace(signed, "ada@", "admin@", 1), "could not be verified"},
		"with SHA-1":                          {s, i.sign(unsigned.xml(), "Assertion", dsig.RSASHA1SignatureMethod, false), "not accepted"},
		"with a digest of SHA-1":              {s, strings.Replace(signed, "http://www.w3.org/2001/04/xmlenc#sha256", "http://www.w3.org/2000/09/xmldsig#sha1", 1), "not accepted"},
		"with HMAC":                           {s, strings.Replace(signed, "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256", "http://www.w3.org/2001/04/xmldsig-more#hmac-sha256", 1), "not accepted"},
		"with MD5":                            {s, strings.Replace(signed, "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256", "http://www.w3.org/2001/04/xmldsig-more#rsa-md5", 1), "not accepted"},
		"with no algorithm":                   {s, strings.Replace(signed, ` Algorithm="http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"`, "", 1), "not accepted"},
		"over comments":                       {s, strings.ReplaceAll(signed, "http://www.w3.org/2001/10/xml-exc-c14n#", "http://www.w3.org/2001/10/xml-exc-c14n#WithComments"), "not accepted"},
		"after a transformation":              {s, strings.Replace(signed, "<ds:Transforms>", `<ds:Transforms><ds:Transform Algorithm="http://www.w3.org/TR/1999/REC-xslt-19991116"/>`, 1), "not accepted"},
		"of nothing":                          {s, reference.ReplaceAllString(signed, ""), ""},
		"of the whole document":               {s, strings.Replace(signed, `URI="#assertion-1"`, `URI=""`, 1), ""},
		"of another element":                  {s, strings.Replace(signed, `URI="#assertion-1"`, `URI="#response-1"`, 1), ""},
		"of two elements":                     {s, reference.ReplaceAllString(signed, "$0$0"), ""},
		"twice":                               {s, wholeSignature.ReplaceAllString(signed, "$0$0"), "twice"},
		"without a value":                     {s, regexp.MustCompile(`(?s)<ds:SignatureValue>.*</ds:SignatureValue>`).ReplaceAllString(signed, ""), ""},
		"that is empty":                       {s, regexp.MustCompile(`(?s)(<ds:SignatureValue>).*(</ds:SignatureValue>)`).ReplaceAllString(signed, "$1$2"), ""},
	} {
		t.Run(name, func(t *testing.T) { refused(t, test.s, f, test.document, test.want) })
	}
	if _, err := s.identify(t.Context(), f, encode(signed)); err != nil {
		t.Errorf("the document that the others are made of: %v", err)
	}
}

var wholeKeyInfo = regexp.MustCompile(`(?s)<ds:KeyInfo.*</ds:KeyInfo>`)

// TestWrappedAssertions moves what was signed to another place and puts something else where
// it was. Each document is tried twice: as it arrives, and without the checks of inspect.
func TestWrappedAssertions(t *testing.T) {
	i := newIDP(t)
	s := newService(t, i, nil)
	f := newFlow()
	a := i.good(s.provider, requestID(f))
	signedAssertion := i.respond(a)
	a.sign = []string{"Response"}
	signedResponse := i.respond(a)

	original := wholeAssertion.FindString(signedAssertion)
	signature := wholeSignature.FindString(original)
	bare := strings.Replace(original, signature, "", 1)
	forged := evil(bare)
	in := func(assertions string) string { return strings.Replace(signedAssertion, original, assertions, 1) }
	inside := func(outer, what string) string {
		return strings.Replace(outer, "</saml:Issuer>", "</saml:Issuer>"+what, 1)
	}
	object := func(what string) string {
		return strings.Replace(signature, "</ds:Signature>", "<ds:Object>"+what+"</ds:Object></ds:Signature>", 1)
	}
	extensions := func(what string) string {
		return strings.Replace(in(forged), "<samlp:Status>", "<samlp:Extensions>"+what+"</samlp:Extensions><samlp:Status>", 1)
	}
	responseSignature := wholeSignature.FindString(signedResponse)
	forgedResponse := func(what string) string {
		outer := strings.Replace(evil(strings.Replace(signedResponse, responseSignature, "", 1)), "response-1", "response-2", 1)
		return inside(outer, what)
	}

	for name, document := range map[string]string{
		"a forged one before":                                         in(forged + original),
		"a forged one after":                                          in(original + forged),
		"a forged one with the same ID before":                        in(strings.ReplaceAll(forged, "assertion-2", "assertion-1") + original),
		"a forged one with the same ID after":                         in(original + strings.ReplaceAll(forged, "assertion-2", "assertion-1")),
		"the original inside a forged one":                            in(inside(forged, original)),
		"the original in the signature of a forged one":               in(inside(forged, object(bare))),
		"the original in Advice":                                      in(strings.Replace(forged, "<saml:Conditions", "<saml:Advice>"+original+"</saml:Advice><saml:Conditions", 1)),
		"the original in Extensions":                                  extensions(original),
		"the original in Extensions, the signature in the forged one": strings.Replace(extensions(bare), forged, inside(forged, signature), 1),
		"only the signature moved":                                    in(inside(forged, signature)),
		"only the signature moved, the same ID":                       in(inside(strings.ReplaceAll(forged, "assertion-2", "assertion-1"), signature)),
		"the forged one in another namespace":                         in(strings.NewReplacer("saml:", "evil:", "<saml:Assertion", `<evil:Assertion xmlns:evil="urn:evil"`).Replace(forged) + original),
		"a signed response in a forged one":                           forgedResponse(signedResponse),
		"a signed response in the signature of a forged one": forgedResponse(strings.Replace(responseSignature, "</ds:Signature>",
			"<ds:Object>"+strings.Replace(signedResponse, responseSignature, "", 1)+"</ds:Object></ds:Signature>", 1)),
		"a forged assertion in a signed response": strings.Replace(signedResponse, "<saml:Assertion", evil(wholeAssertion.FindString(signedResponse))+"<saml:Assertion", 1),
	} {
		t.Run(name, func(t *testing.T) {
			refused(t, s, f, document, "")
			m, err := s.provider.source.get(t.Context(), false)
			if err != nil {
				t.Fatal(err)
			}
			s := newService(t, i, nil)
			assertion, err := s.verify(t.Context(), m, f, []byte(document))
			if err == nil && (assertion.Subject.NameID.Value != "ada" || assertion.ID != "assertion-1") {
				t.Errorf("the library alone takes the forged assertion: %+v", assertion.Subject.NameID)
			}
		})
	}
	if _, err := s.identify(t.Context(), f, encode(signedAssertion)); err != nil {
		t.Errorf("the document that the others are made of: %v", err)
	}
}

// TestDocumentsWithTwoMeanings are signed, so the provider wrote them, for example with a
// name that a person chose.
func TestDocumentsWithTwoMeanings(t *testing.T) {
	i := newIDP(t)
	s := newService(t, i, nil)
	f := newFlow()
	a := i.good(s.provider, requestID(f))
	signed := i.respond(a)
	for name, test := range map[string]struct{ document, want string }{
		"a comment in the NameID":     {strings.Replace(signed, ">ada<", ">ad<!-- -->a<", 1), "comment"},
		"a comment in the email":      {strings.Replace(signed, "ada@example.com", "ada@example.com<!---->.evil.test", 1), "comment"},
		"a comment elsewhere":         {strings.Replace(signed, "<samlp:Status>", "<!-- --><samlp:Status>", 1), "comment"},
		"CDATA":                       {strings.Replace(signed, ">ada<", "><![CDATA[ada]]><", 1), "CDATA"},
		"a processing instruction":    {strings.Replace(signed, ">ada<", ">ad<?x y?>a<", 1), "processing instruction"},
		"a second declaration":        {strings.Replace(signed, "<samlp:Status>", `<?xml version="1.0"?><samlp:Status>`, 1), "processing instruction"},
		"an element inside of a text": {strings.Replace(signed, "ada@example.com", "ada@<b/>example.com", 1), "both text and elements"},
		"a DTD":                       {`<!DOCTYPE x>` + signed, "DTD"},
		"an entity":                   {`<!DOCTYPE x [<!ENTITY who "mallory">]>` + strings.Replace(signed, ">ada<", ">&who;<", 1), "DTD"},
		"an external entity":          {`<!DOCTYPE x [<!ENTITY who SYSTEM "file:///etc/passwd">]>` + strings.Replace(signed, ">ada<", ">&who;<", 1), "DTD"},
		"many entities":               {`<!DOCTYPE x [<!ENTITY a "aaaaaaaa"><!ENTITY b "&a;&a;&a;&a;">]>` + signed, "DTD"},
		"an entity that is not known": {strings.Replace(signed, ">ada<", ">&who;<", 1), "not valid XML"},
		"UTF-16":                      {`<?xml version="1.0" encoding="UTF-16"?>` + signed, "not valid XML"},
		"UTF-7":                       {`<?xml version="1.0" encoding="UTF-7"?>` + signed, "not valid XML"},
		"an attribute twice":          {strings.Replace(signed, `Name="email"`, `Name="other" Name="email"`, 1), "twice"},
		"an ID twice":                 {strings.Replace(signed, `ID="response-1"`, `ID="assertion-1"`, 1), "same ID"},
		"two roots":                   {signed + signed, "several roots"},
		"text after the end":          {signed + "x", "outside of its root"},
		"half of it":                  {signed[:len(signed)/2], "not valid XML"},
		"nothing":                     {"", "empty"},
		"no XML":                      {"hello", "outside of its root"},
		"another document":            {"<html/>", "not a response"},
		"an encrypted assertion":      {wholeAssertion.ReplaceAllString(signed, `<saml:EncryptedAssertion><xenc:EncryptedData xmlns:xenc="http://www.w3.org/2001/04/xmlenc#"/></saml:EncryptedAssertion>`), "encrypted"},
		"an encrypted NameID":         {strings.Replace(signed, "<saml:NameID", "<saml:EncryptedID/><saml:NameID", 1), "encrypted"},
		"many namespaces":             {strings.Replace(signed, "<samlp:Response ", "<samlp:Response "+manyNamespaces(4000), 1), "namespace declarations"},
		"a large document":            {strings.Replace(signed, "<samlp:Status>", "<samlp:Status>"+strings.Repeat(" ", maxDocument), 1), "128 KiB"},
		"a deep document":             {strings.Replace(signed, "<samlp:Status>", strings.Repeat("<a>", 100)+strings.Repeat("</a>", 100)+"<samlp:Status>", 1), "too many elements"},
		"many elements":               {strings.Replace(signed, "<samlp:Status>", strings.Repeat("<a/>", 3000)+"<samlp:Status>", 1), "too many elements"},
	} {
		t.Run(name, func(t *testing.T) { refused(t, s, f, test.document, test.want) })
	}
	if _, err := s.identify(t.Context(), f, "!"); err == nil {
		t.Error("something that is not base64 is accepted")
	}

	// The signature does not cover a namespace that nothing uses. A parser that takes its
	// name for that of an attribute would read another format, or another attribute.
	for _, added := range [][2]string{
		{"<saml:NameID ", `<saml:NameID xmlns:Format="urn:x" xmlns:NameQualifier="x" `},
		{`<saml:Attribute Name="name"`, `<saml:Attribute xmlns:Name="email" Name="name"`},
	} {
		document := strings.Replace(signed, added[0], added[1], 1)
		if document == signed {
			t.Fatalf("%s is not there", added[0])
		}
		f := newFlow()
		document = strings.Replace(i.respond(i.good(s.provider, requestID(f))), added[0], added[1], 1)
		person, err := s.identify(t.Context(), f, encode(document))
		if err == nil && (person.Subject != "persistent ada" || person.Email != "ada@example.com" || person.Name != "Ada") {
			t.Errorf("%s changes the person to %+v", added[1], person)
		}
	}
}

func manyNamespaces(n int) string {
	var declared strings.Builder
	for i := range n {
		fmt.Fprintf(&declared, `xmlns:n%d="u" `, i)
	}
	return declared.String()
}

// TestASlowProviderStopsNobody asks while the metadata is being read.
func TestASlowProviderStopsNobody(t *testing.T) {
	i := newIDP(t)
	s := newService(t, i, nil)
	s.provider.source.turn <- struct{}{} // Someone is reading it, for ever.
	f := newFlow()
	if _, err := s.identify(t.Context(), f, encode(i.respond(i.good(s.provider, requestID(f))))); err != nil {
		t.Error(err)
	}
	// Whoever has a wrong signature waits for it, and only a few can.
	for range maxRenewing {
		s.renewing <- struct{}{}
	}
	stranger := newIDP(t)
	stranger.entityID = i.entityID
	f = newFlow()
	if _, err := s.identify(t.Context(), f, encode(stranger.respond(stranger.good(s.provider, requestID(f))))); !errors.Is(err, errBusy) {
		t.Errorf("got %v", err)
	}
	f = newFlow()
	if _, err := s.identify(t.Context(), f, encode(i.respond(i.good(s.provider, requestID(f))))); err != nil {
		t.Error(err)
	}
}

func TestPeopleByAnAttribute(t *testing.T) {
	i := newIDP(t)
	const subjectID = "urn:oasis:names:tc:SAML:attribute:subject-id"
	for name, test := range map[string]struct{ attribute, value, subject, want string }{
		"a number":                   {"uid", "4711", "attribute uid 4711", ""},
		"an email":                   {"uid", "ada@example.com", "", "looks like an email"},
		"an identifier with a scope": {subjectID, "4711@example.com", "attribute " + subjectID + " 4711@example.com", ""},
		"nothing":                    {"uid", "", "", "no attribute"},
		"two values":                 {"uid", "1</saml:AttributeValue><saml:AttributeValue>2", "", "several values"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newService(t, i, func(c *config.SAMLProvider) { c.IDAttribute = test.attribute })
			f := newFlow()
			a := i.good(s.provider, requestID(f))
			a.format, a.nameID = "urn:oasis:names:tc:SAML:2.0:nameid-format:transient", "changes"
			a.attributes = append(a.attributes, [2]string{test.attribute, test.value})
			person, err := s.identify(t.Context(), f, encode(i.respond(a)))
			if test.want == "" && (err != nil || person.Subject != test.subject) || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Errorf("got %+v, %v", person, err)
			}
		})
	}
}

func TestWithoutDomainsTheEmailProvesNothing(t *testing.T) {
	i := newIDP(t)
	s := newService(t, i, func(c *config.SAMLProvider) { c.AllowedDomains = nil })
	f := newFlow()
	person, err := s.identify(t.Context(), f, encode(i.respond(i.good(s.provider, requestID(f)))))
	if err != nil || person.Email != "" || person.MayConnect || person.Domain != "example.com" {
		t.Errorf("got %+v, %v", person, err)
	}
}

func TestCertificatesDuringAChange(t *testing.T) {
	i, next := newIDP(t), newIDP(t)
	next.entityID = i.entityID
	accepts := func(s *Service, by *idp, without bool) bool {
		f := newFlow()
		a := by.good(s.provider, requestID(f))
		a.noCertificate = without
		_, err := s.identify(t.Context(), f, encode(by.respond(a)))
		return err == nil
	}
	both := newService(t, i, nil, i.cert, next.cert)
	for _, without := range []bool{false, true} {
		if !accepts(both, i, without) || !accepts(both, next, without) {
			t.Error("one of two certificates is refused")
		}
	}

	s := newService(t, i, nil)
	if accepts(s, next, false) {
		t.Fatal("a certificate that nobody announced is accepted")
	}
	// The file changes while Plotgres runs.
	if err := os.WriteFile(s.provider.config.MetadataFile, []byte(i.metadata("https://idp.test/sign-in", next.cert)), 0o600); err != nil {
		t.Fatal(err)
	}
	if accepts(s, next, false) {
		t.Error("the metadata is read again without a pause")
	}
	s.provider.source.asked = time.Now().Add(-retryDelay)
	if !accepts(s, next, false) {
		t.Error("the new certificate is not found")
	}
	if accepts(s, i, false) {
		t.Error("the withdrawn certificate is still accepted")
	}
}

func TestMetadataOfTheProvider(t *testing.T) {
	i := newIDP(t)
	weakKey, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Skip("this Go makes no weak keys:", err)
	}
	const address = "https://idp.test/sign-in"
	good := i.metadata(address, i.cert)
	for name, test := range map[string]struct{ document, want string }{
		"good":                        {good, ""},
		"a byte order mark":           {"\xef\xbb\xbf" + good, ""},
		"a weak key beside a good":    {i.metadata(address, newCertificate(t, weakKey, time.Now().Add(time.Hour)), i.cert), ""},
		"an elliptic curve":           {i.metadata(address, newCertificate(t, newECDSA(t), time.Now().Add(time.Hour))), "not RSA"},
		"only a weak key":             {i.metadata(address, newCertificate(t, weakKey, time.Now().Add(time.Hour))), "1024 bits"},
		"no certificate":              {i.metadata(address), "no certificate"},
		"a broken certificate":        {i.metadata(address, []byte("x")), "certificate that is not valid"},
		"a page":                      {"<!DOCTYPE html><html></html>", "page for people"},
		"another document":            {"<a/>", "not metadata"},
		"no document":                 {"", "empty"},
		"several providers":           {`<EntitiesDescriptor xmlns="urn:oasis:names:tc:SAML:2.0:metadata">` + strings.TrimPrefix(good, `<?xml version="1.0"?>`) + `</EntitiesDescriptor>`, "several providers"},
		"an application":              {strings.ReplaceAll(good, "IDPSSODescriptor", "SPSSODescriptor"), "metadata of an application"},
		"no name":                     {strings.Replace(good, i.entityID, "", 1), "entity ID"},
		"no address for the redirect": {strings.Replace(good, "HTTP-Redirect", "SOAP", 1), "HTTP-Redirect"},
		"an address without TLS":      {i.metadata("http://idp.test/sign-in", i.cert), "https://"},
		"a script as the address":     {i.metadata("javascript:alert(1)", i.cert), ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseMetadata([]byte(test.document), "https://idp.test/metadata")
			wantError := test.want != "" || name == "a script as the address"
			if (err != nil) != wantError || err != nil && !strings.Contains(err.Error(), test.want) {
				t.Errorf("got %v, want %q", err, test.want)
			}
		})
	}
}

func TestMetadataThatHasExpired(t *testing.T) {
	i := newIDP(t)
	good := i.metadata("https://idp.test/sign-in", i.cert)
	past := `validUntil="2020-01-02T03:04:05Z"`
	for name, document := range map[string]string{
		"the provider": strings.Replace(good, "entityID=", past+" entityID=", 1),
		"its role":     strings.Replace(good, "<IDPSSODescriptor", "<IDPSSODescriptor "+past, 1),
	} {
		t.Run(name, func(t *testing.T) {
			s := newService(t, i, nil)
			if problem := s.provider.source.problem(); problem != "" {
				t.Errorf("there is a problem: %s", problem)
			}
			if err := os.WriteFile(s.provider.config.MetadataFile, []byte(document), 0o600); err != nil {
				t.Fatal(err)
			}
			// What can still be used is not replaced by it.
			source := s.provider.source
			source.asked = time.Now().Add(-retryDelay)
			if m, err := source.get(t.Context(), true); err != nil || !m.until.IsZero() {
				t.Errorf("got %+v, %v", m, err)
			}

			logs := &bytes.Buffer{}
			provider, err := NewProvider(s.provider.config, slog.New(slog.NewJSONHandler(logs, nil)), nil, pgdial.NewDialer(nil, nil), home)
			if err != nil {
				t.Fatal(err)
			}
			if err := provider.Check(t.Context()); err != nil {
				t.Errorf("it stops the start: %v", err)
			}
			provider.Load(t.Context())
			provider.source.asked = time.Time{}
			provider.source.refresh(t.Context())
			if strings.Count(logs.String(), "nobody can sign in with SAML") != 1 || !strings.Contains(logs.String(), "valid only until 2020-01-02T03:04:05Z") {
				t.Errorf("the log does not say it once: %s", logs)
			}
			if _, err := provider.source.get(t.Context(), false); err == nil {
				t.Error("it is used")
			}
			method := provider.Methods()[0]
			if !strings.Contains(method.Problem(), "2020-01-02 03:04 UTC") || method.Issuers[0].Current() != issuerPrefix+i.entityID {
				t.Errorf("the settings say %q about %q", method.Problem(), method.Issuers[0].Current())
			}
			// With another file, it works without a restart.
			if err := os.WriteFile(s.provider.config.MetadataFile, []byte(good), 0o600); err != nil {
				t.Fatal(err)
			}
			provider.source.asked = time.Time{}
			provider.source.refresh(t.Context())
			if _, err := provider.source.get(t.Context(), false); err != nil || method.Problem() != "" {
				t.Errorf("got %v and %q", err, method.Problem())
			}
		})
	}
}

func TestGroupsOfAnAnswer(t *testing.T) {
	i := newIDP(t)
	const source = "http://schemas.microsoft.com/ws/2008/06/identity/claims/groups"
	s := newService(t, i, func(c *config.SAMLProvider) { c.Groups.Source = source })
	attribute := func(name, values string) string {
		return `<saml:AttributeStatement><saml:Attribute Name="` + name + `">` + values + `</saml:Attribute></saml:AttributeStatement>`
	}
	value := func(texts ...string) (all string) {
		for _, text := range texts {
			all += "<saml:AttributeValue>" + text + "</saml:AttributeValue>"
		}
		return all
	}
	for name, test := range map[string]struct {
		more string
		want auth.Groups
	}{
		"several":              {attribute(source, value("a", "b")), auth.Groups{Names: []string{"a", "b"}}},
		"each on its own":      {attribute(source, value("a")) + attribute(source, value("b")), auth.Groups{Names: []string{"a", "b"}}},
		"exactly as they are":  {attribute(source, value(" Admins", "admins ", "cn=a,ou=b", "&lt;b&gt;")), auth.Groups{Names: []string{" Admins", "admins ", "cn=a,ou=b", "<b>"}}},
		"no attribute":         {"", auth.Groups{}},
		"an attribute without": {attribute(source, ""), auth.Groups{}},
		"an empty value":       {attribute(source, value("")), auth.Groups{}},
		"another attribute":    {attribute("groups", value("a")), auth.Groups{}},
		"another case":         {attribute(strings.ToUpper(source), value("a")), auth.Groups{}},
		"only a link to them":  {attribute(groupsLink, value("https://graph.windows.net/a/users/b/getMemberObjects")), auth.Groups{Problem: auth.GroupsNotSent}},
		"a person and no text": {attribute(source, "<saml:AttributeValue><saml:NameID>a</saml:NameID></saml:AttributeValue>"), auth.Groups{Problem: auth.GroupsUnreadable}},
		"a link beside some":   {attribute(source, value("a")) + attribute(groupsLink, value("x")), auth.Groups{Names: []string{"a"}, Problem: auth.GroupsNotSent}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFlow()
			a := i.good(s.provider, requestID(f))
			a.more = test.more
			person, err := s.identify(t.Context(), f, encode(i.respond(a)))
			if err != nil {
				t.Fatal(err)
			}
			if person.Groups.At.IsZero() {
				t.Error("nobody knows when it was said")
			}
			test.want.At = person.Groups.At
			if !reflect.DeepEqual(*person.Groups, test.want) {
				t.Errorf("got %+v", *person.Groups)
			}
		})
	}
}
