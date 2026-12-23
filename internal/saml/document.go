package saml

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

const (
	protocolNamespace   = "urn:oasis:names:tc:SAML:2.0:protocol"
	assertionNamespace  = "urn:oasis:names:tc:SAML:2.0:assertion"
	metadataNamespace   = "urn:oasis:names:tc:SAML:2.0:metadata"
	signatureNamespace  = "http://www.w3.org/2000/09/xmldsig#"
	encryptionNamespace = "http://www.w3.org/2001/04/xmlenc#"

	statusSuccess = "urn:oasis:names:tc:SAML:2.0:status:Success"
	// These two mean that the person did not sign in, or may not.
	statusAuthnFailed   = "urn:oasis:names:tc:SAML:2.0:status:AuthnFailed"
	statusRequestDenied = "urn:oasis:names:tc:SAML:2.0:status:RequestDenied"
)

// The limits of an answer. One with the groups of a person has a few hundred elements.
const (
	maxDocument = 128 << 10
	maxDepth    = 24
	maxElements = 2000
)

// The algorithms that are accepted. Everything else is refused, not only SHA-1. ECDSA is
// missing because the library reads its signatures in another form than the standard has.
var (
	signatureMethods = []string{
		"http://www.w3.org/2001/04/xmldsig-more#rsa-sha256",
		"http://www.w3.org/2001/04/xmldsig-more#rsa-sha384",
		"http://www.w3.org/2001/04/xmldsig-more#rsa-sha512",
	}
	digestMethods = []string{
		"http://www.w3.org/2001/04/xmlenc#sha256",
		"http://www.w3.org/2001/04/xmldsig-more#sha384",
		"http://www.w3.org/2001/04/xmlenc#sha512",
	}
	exclusiveCanonicalization = "http://www.w3.org/2001/10/xml-exc-c14n#"
	transforms                = []string{"http://www.w3.org/2000/09/xmldsig#enveloped-signature", exclusiveCanonicalization}
)

// outline is what is known about an answer before its signature was checked. Nothing in it
// may decide who someone is.
type outline struct {
	// assertionID is the ID of the only assertion. It is empty if there is none.
	assertionID string
	// status has the codes that the provider gives for the outcome, the most general first.
	status []string
}

// inspect refuses every document that has more than one way to be read, or a part that no
// answer needs. The library checks signatures and knows most attacks. This knows only what
// a plain answer looks like, so an attack has to get past both.
func inspect(document []byte) (outline, error) {
	if len(document) > maxDocument {
		return outline{}, fmt.Errorf("the answer has more than %d KiB. The provider should send fewer attributes, for example no groups", maxDocument>>10)
	}
	// This finds a DTD, and with it every entity, comments and CDATA, without a parser that
	// could overlook one: these characters can be nowhere else.
	if bytes.Contains(document, []byte("<!")) {
		return outline{}, errors.New("the answer has a DTD, a comment or CDATA")
	}
	var (
		found      outline
		assertions int
		signatures = map[string]int{} // by the parent
		ids        = map[string]bool{}
	)
	err := walk(document, func(path []xml.Name, element xml.StartElement) error {
		name, parent, depth := element.Name, xml.Name{}, len(path)
		if depth > 1 {
			parent = path[depth-2]
		}
		for _, attribute := range element.Attr {
			if attribute.Name.Space == "" && strings.EqualFold(attribute.Name.Local, "id") {
				if attribute.Value == "" || ids[attribute.Value] {
					return errors.New("the answer has the same ID twice")
				}
				ids[attribute.Value] = true
			}
		}
		algorithm := func(allowed ...string) error {
			if value := attribute(element, "Algorithm"); !slices.Contains(allowed, value) {
				return fmt.Errorf("the algorithm %q of the signature is not accepted", value)
			}
			return nil
		}
		if depth == 1 && name != (xml.Name{Space: protocolNamespace, Local: "Response"}) {
			return errors.New("the answer is not a response of SAML 2.0")
		}
		if name.Space == encryptionNamespace || strings.HasPrefix(name.Local, "Encrypted") {
			return errors.New("the answer is encrypted, which is not supported. Turn off the encryption of assertions at the provider")
		}
		// By the local name alone, so that no namespace hides one.
		switch name.Local {
		case "Response":
			if depth != 1 {
				return errors.New("the answer has another response inside")
			}
		case "StatusCode":
			found.status = append(found.status, attribute(element, "Value"))
		case "Assertion":
			assertions++
			if assertions > 1 {
				return errors.New("the answer has several assertions")
			}
			if depth != 2 || name.Space != assertionNamespace {
				return errors.New("the assertion is not where it belongs")
			}
			if found.assertionID = attribute(element, "ID"); found.assertionID == "" {
				return errors.New("the assertion has no ID")
			}
		case "Signature":
			if name.Space != signatureNamespace || depth != 2 && (depth != 3 || parent.Local != "Assertion") {
				return errors.New("a signature is not where it belongs")
			}
			if signatures[parent.Local]++; signatures[parent.Local] > 1 {
				return errors.New("something is signed twice")
			}
		}
		if name.Space == signatureNamespace {
			switch name.Local {
			case "Object", "Manifest", "SignatureProperties", "RetrievalMethod":
				return fmt.Errorf("a signature has the part %s", name.Local)
			case "SignatureMethod":
				return algorithm(signatureMethods...)
			case "DigestMethod":
				return algorithm(digestMethods...)
			case "CanonicalizationMethod":
				return algorithm(exclusiveCanonicalization)
			case "Transform":
				return algorithm(transforms...)
			}
		}
		return nil
	})
	return found, err
}

func attribute(element xml.StartElement, name string) string {
	for _, a := range element.Attr {
		if a.Name.Space == "" && a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// walk calls visit for each element with the names from the root to it. It refuses what is
// not well-formed, and what parsers understand differently.
func walk(document []byte, visit func(path []xml.Name, element xml.StartElement) error) error {
	decoder := xml.NewDecoder(bytes.NewReader(document)) // It is strict and knows only UTF-8.
	type content struct{ text, elements bool }
	var (
		path     []xml.Name
		contents []content
		elements int
	)
	for {
		start := decoder.InputOffset()
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			if elements == 0 {
				return errors.New("the document is empty")
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("the document is not valid XML: %w", err)
		}
		switch token := token.(type) {
		case xml.StartElement:
			if elements++; elements > maxElements || len(path) == maxDepth {
				return errors.New("the document has too many elements")
			}
			if len(path) == 0 && elements > 1 {
				return errors.New("the document has several roots")
			}
			if len(path) > 0 {
				contents[len(contents)-1].elements = true
			}
			path, contents = append(path, token.Name), append(contents, content{})
			seen := map[xml.Name]bool{}
			for _, a := range token.Attr {
				if seen[a.Name] {
					return fmt.Errorf("an element has the attribute %s twice", a.Name.Local)
				}
				seen[a.Name] = true
			}
			if err := visit(path, token); err != nil {
				return err
			}
		case xml.EndElement:
			// Some parsers join the texts around an element, and others take only the first.
			if last := contents[len(contents)-1]; last.text && last.elements {
				return fmt.Errorf("the element %s has both text and elements", token.Name.Local)
			}
			path, contents = path[:len(path)-1], contents[:len(contents)-1]
		case xml.CharData:
			if len(bytes.TrimSpace(token)) == 0 {
				continue
			}
			if len(path) == 0 {
				return errors.New("the document has text outside of its root")
			}
			contents[len(contents)-1].text = true
		case xml.ProcInst:
			if token.Target != "xml" || start != 0 {
				return errors.New("the document has a processing instruction")
			}
		}
	}
}
