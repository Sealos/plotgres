package themes

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Sealos/plotgres/internal/server"
)

const (
	// format and version are what a file with a theme begins with. A change that older versions of Plotgres
	// cannot read needs another version.
	format  = "plotgres-theme"
	version = 1

	// maxDocument is the most bytes of a document. One that Plotgres wrote has less than a tenth of it, unless its
	// name has many characters that need an escape.
	maxDocument = 4 << 10
	maxName     = 60
)

var color = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// Theme is what a person chooses. The browser works out all other colours.
type Theme struct {
	Name     string `json:"name"`
	Accent   string `json:"accent"`
	Ground   string `json:"ground"`
	Rail     string `json:"rail"`
	Contrast string `json:"contrast"`
}

// fields are those of a document, all of them required.
var fields = []string{"format", "version", "name", "accent", "ground", "rail", "contrast"}

var errNoTheme = server.Invalid("invalid_theme", "This is not a theme. A theme is one JSON object.")

// parse reads a theme as people share it. It accepts nothing but the fields that it knows, and names the first one
// that is wrong. web/src/theme/document.ts does the same, and both read documentCases.json.
func parse(document []byte) (Theme, error) {
	values, err := readObject(document)
	if err != nil {
		return Theme{}, err
	}
	for _, field := range fields {
		if _, ok := values[field]; !ok {
			return Theme{}, server.Invalid("invalid_"+field, fmt.Sprintf("The field %q is missing.", field))
		}
	}
	if values["format"] != text(format) {
		return Theme{}, server.Invalid("invalid_format", fmt.Sprintf("The field \"format\" must be %q.", format))
	}
	if number, err := strconv.ParseFloat(values["version"].text, 64); err != nil || number != version || values["version"].kind != jsontext.KindNumber {
		return Theme{}, server.Invalid("invalid_version", "The field \"version\" must be "+strconv.Itoa(version)+". Another one may need a newer Plotgres.")
	}
	name := values["name"]
	name.text = strings.TrimFunc(name.text, isSpace)
	if name.kind != jsontext.KindString {
		return Theme{}, server.Invalid("invalid_name", "The field \"name\" must be a text.")
	}
	if err := server.CheckLine("name", name.text, 1, maxName); err != nil {
		return Theme{}, err
	}
	if !strings.ContainsFunc(name.text, isVisible) {
		return Theme{}, server.Invalid("invalid_name", "The name must have a character that can be seen.")
	}
	for _, field := range []string{"accent", "ground", "rail"} {
		v := values[field]
		v.text = strings.ToLower(v.text)
		if v.kind != jsontext.KindString || !color.MatchString(v.text) {
			return Theme{}, server.Invalid("invalid_"+field, fmt.Sprintf("The field %q must be a colour like \"#a8d1f7\".", field))
		}
		values[field] = v
	}
	contrast := values["contrast"]
	if contrast != text(normalContrast) && contrast != text(highContrast) {
		return Theme{}, server.Invalid("invalid_contrast", fmt.Sprintf("The field \"contrast\" must be %q or %q.", normalContrast, highContrast))
	}
	return Theme{name.text, values["accent"].text, values["ground"].text, values["rail"].text, contrast.text}, nil
}

// isSpace is what JavaScript trims from a text, so that the browser and the server agree about a name.
func isSpace(r rune) bool { return r == '\ufeff' || r != '\u0085' && unicode.IsSpace(r) }

// isVisible leaves out marks, spaces, what only formats, and the characters that look empty although Unicode calls them letters or symbols.
func isVisible(r rune) bool {
	return unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S) && !strings.ContainsRune("\u115f\u1160\u2800\u3164\uffa0", r)
}

// value is a text or a number, as it was written.
type value struct {
	kind jsontext.Kind
	text string
}

func text(of string) value { return value{jsontext.KindString, of} }

// readObject returns the values of a flat object. The decoder refuses names that are there twice, and what is no UTF-8.
func readObject(document []byte) (map[string]value, error) {
	decoder := jsontext.NewDecoder(bytes.NewReader(document))
	if start, err := decoder.ReadToken(); err != nil || start.Kind() != jsontext.KindBeginObject {
		return nil, errNoTheme
	}
	values := map[string]value{}
	for {
		name, err := decoder.ReadToken()
		if err != nil {
			return nil, refuse(err)
		}
		if name.Kind() == jsontext.KindEndObject {
			break
		}
		field := name.String()
		if !slices.Contains(fields, field) {
			return nil, server.Invalid("unknown_field", fmt.Sprintf("A theme has no field %q.", shorten(field)))
		}
		content, err := decoder.ReadToken()
		if err != nil {
			return nil, refuse(err)
		}
		if kind := content.Kind(); kind == jsontext.KindBeginObject || kind == jsontext.KindBeginArray {
			return nil, server.Invalid("invalid_"+field, fmt.Sprintf("The field %q must be a single value.", field))
		}
		values[field] = value{content.Kind(), content.String()}
	}
	if _, err := decoder.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, errNoTheme
	}
	return values, nil
}

func refuse(err error) error {
	if errors.Is(err, jsontext.ErrDuplicateName) {
		return server.Invalid("duplicate_field", "A field is there twice.")
	}
	return errNoTheme
}

// shorten is for a name that somebody else chose.
func shorten(name string) string {
	const most = 40
	if runes := []rune(name); len(runes) > most {
		return string(runes[:most]) + "…"
	}
	return name
}
