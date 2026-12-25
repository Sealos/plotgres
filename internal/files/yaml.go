package files

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// The fields of a file are those that the types have in the API. So nothing has to be added here when a question or a
// dashboard gets another setting. What has the zero value is left out, because leaving it out means the same.

// usual has the settings whose usual value is not the zero one. Reading fills it in, see questions.Draft.
var usual = map[string]string{
	"combine": "none", "number_style": "auto", "date_style": "auto", "right_number_style": "auto",
}

// always has the numbers that are written also if they are zero, because a place or a range without one is hard to read.
var always = map[string]bool{"x": true, "y": true, "width": true, "height": true, "column": true, "from": true}

// write returns a file. It writes the same text for the same value each time.
func write(value any) []byte {
	var b bytes.Buffer
	writeFields(&b, reflect.Indirect(reflect.ValueOf(value)), 0, false)
	return b.Bytes()
}

type field struct {
	name  string
	value reflect.Value
}

// fieldsOf returns the fields that a file has, in the order of the type. Those of an embedded struct are its own.
func fieldsOf(v reflect.Value) []field {
	var all []field
	for i := range v.NumField() {
		declared := v.Type().Field(i)
		name, _, _ := strings.Cut(declared.Tag.Get("json"), ",")
		switch {
		case declared.Anonymous && name == "":
			all = append(all, fieldsOf(v.Field(i))...)
		case !declared.IsExported() || name == "-" || name == "":
		default:
			value := v.Field(i)
			if !isLeftOut(name, value) {
				all = append(all, field{name, value})
			}
		}
	}
	return all
}

// typesOf adds the types of the fields that a file can have, by their names.
func typesOf(t reflect.Type, types map[string]reflect.Type) {
	for i := range t.NumField() {
		declared := t.Field(i)
		name, _, _ := strings.Cut(declared.Tag.Get("json"), ",")
		if declared.Anonymous && name == "" {
			typesOf(declared.Type, types)
		} else if declared.IsExported() && name != "-" && name != "" {
			types[name] = declared.Type
		}
	}
}

// namesOf returns what fieldsOf can have, in the order of the type.
func namesOf(t reflect.Type) (names []string) {
	for i := range t.NumField() {
		declared := t.Field(i)
		name, _, _ := strings.Cut(declared.Tag.Get("json"), ",")
		if declared.Anonymous && name == "" {
			names = append(names, namesOf(declared.Type)...)
		} else if declared.IsExported() && name != "-" && name != "" {
			names = append(names, name)
		}
	}
	return names
}

func isLeftOut(name string, v reflect.Value) bool {
	if always[name] && (v.Kind() == reflect.Int || v.Kind() == reflect.Float64) {
		return false
	}
	if (v.Kind() == reflect.Slice || v.Kind() == reflect.Map) && v.Len() == 0 {
		return true
	}
	return v.IsZero() || v.Kind() == reflect.String && usual[name] != "" && v.String() == usual[name]
}

// writeFields writes a mapping. If inList is true, the first field stands behind the hyphen of its item.
func writeFields(b *bytes.Buffer, v reflect.Value, indent int, inList bool) {
	for _, f := range fieldsOf(v) {
		if !inList {
			b.WriteString(strings.Repeat("  ", indent))
		}
		inList = false
		b.WriteString(f.name + ":")
		writeValue(b, f.value, indent)
	}
}

// writeValue writes what follows a name and its colon, with the end of the line.
func writeValue(b *bytes.Buffer, v reflect.Value, indent int) {
	if text, ok := textOf(v); ok {
		b.WriteString(" ")
		writeText(b, text, indent+1)
		return
	}
	switch v.Kind() { //nolint:exhaustive // The others are written as they are.
	case reflect.Pointer:
		writeValue(b, v.Elem(), indent)
	case reflect.Struct:
		if len(fieldsOf(v)) == 0 {
			b.WriteString(" {}\n")
			return
		}
		b.WriteString("\n")
		writeFields(b, v, indent+1, false)
	case reflect.Map:
		if v.Len() == 0 {
			b.WriteString(" {}\n")
			return
		}
		b.WriteString("\n")
		keys := make([]string, 0, v.Len())
		for _, key := range v.MapKeys() {
			keys = append(keys, key.String())
		}
		for _, key := range slices.Sorted(slices.Values(keys)) {
			b.WriteString(strings.Repeat("  ", indent+1))
			writeLine(b, key)
			b.WriteString(":")
			writeValue(b, v.MapIndex(reflect.ValueOf(key).Convert(v.Type().Key())), indent+1)
		}
	case reflect.Slice:
		if v.Len() == 0 {
			b.WriteString(" []\n")
			return
		}
		b.WriteString("\n")
		for i := range v.Len() {
			b.WriteString(strings.Repeat("  ", indent+1) + "- ")
			writeItem(b, v.Index(i), indent+2)
		}
	default:
		b.WriteString(" " + fmt.Sprint(v.Interface()) + "\n")
	}
}

func writeItem(b *bytes.Buffer, v reflect.Value, indent int) {
	switch {
	case v.Kind() == reflect.Pointer && !v.IsNil():
		writeItem(b, v.Elem(), indent)
	case v.Kind() == reflect.Struct && len(fieldsOf(v)) > 0:
		writeFields(b, v, indent, true)
	case v.Kind() == reflect.Struct:
		b.WriteString("{}\n")
	case v.Kind() == reflect.String:
		writeText(b, v.String(), indent)
	default:
		b.WriteString(fmt.Sprint(v.Interface()) + "\n")
	}
}

// textOf returns the text of what is written as one, also of a time.
func textOf(v reflect.Value) (string, bool) {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return "", false
		}
		return textOf(v.Elem())
	}
	if v.Kind() == reflect.String {
		return v.String(), true
	}
	if marshaler, ok := v.Interface().(encoding.TextMarshaler); ok {
		text, err := marshaler.MarshalText()
		return string(text), err == nil
	}
	return "", false
}

// writeText writes a text with several lines as a block, so that people can read and compare it.
func writeText(b *bytes.Buffer, text string, indent int) {
	if !strings.Contains(strings.TrimSuffix(text, "\n"), "\n") || !fitsBlock(text) {
		writeLine(b, text)
		b.WriteString("\n")
		return
	}
	body := strings.TrimRight(text, "\n")
	end := "-"
	switch len(text) - len(body) {
	case 0:
	case 1:
		end = ""
	default:
		end = "+"
	}
	b.WriteString("|")
	if strings.HasPrefix(body, " ") || strings.HasPrefix(body, "\t") || strings.HasPrefix(body, "\n") { // Otherwise the first line would decide the indentation.
		b.WriteString("2")
	}
	b.WriteString(end + "\n")
	if end == "+" {
		body = strings.TrimSuffix(text, "\n")
	}
	for line := range strings.SplitSeq(body, "\n") {
		if line != "" {
			b.WriteString(strings.Repeat("  ", indent) + line)
		}
		b.WriteString("\n")
	}
}

// fitsBlock is false for what a block cannot have, or what an editor could change without anybody noticing.
func fitsBlock(text string) bool {
	return utf8.ValidString(text) && strings.TrimSpace(text) != "" && !strings.ContainsFunc(text, func(c rune) bool {
		return c != '\n' && c != '\t' && !isVisible(c)
	})
}

func isVisible(c rune) bool {
	return unicode.IsPrint(c) || c == '\u00a0'
}

// plain is what needs no quotes. It is narrower than YAML, so that no reader can take it for something else.
var plain = regexp.MustCompile(`^([\pL_/][\pL\pN_./@+ ()%€$-]*|[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12})$`)

var words = map[string]bool{"true": true, "false": true, "yes": true, "no": true, "on": true, "off": true, "y": true, "n": true, "null": true}

func writeLine(b *bytes.Buffer, text string) {
	if plain.MatchString(text) && !words[strings.ToLower(text)] && !strings.HasSuffix(text, " ") {
		b.WriteString(text)
		return
	}
	// Between double quotes, YAML reads what JSON does.
	b.WriteString(`"`)
	for _, c := range text {
		switch {
		case c == '"' || c == '\\':
			b.WriteRune('\\')
			b.WriteRune(c)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\t':
			b.WriteString(`\t`)
		case isVisible(c) && c != '\ufeff':
			b.WriteRune(c)
		case c <= 0xffff:
			fmt.Fprintf(b, `\u%04x`, c)
		default:
			fmt.Fprintf(b, `\U%08x`, c)
		}
	}
	b.WriteString(`"`)
}

const maxDepth = 20

var errAnchor = errors.New("anchors and aliases are not allowed. Write the value again, or put a text that begins with * or & in quotes")

var errSeveral = errors.New("a file has only one item")

// parse reads a file into plain values: maps, lists, texts, numbers and booleans. Anchors are refused, because a small file
// could become a large one with them, and so are types of its own.
func parse(content []byte) (map[string]any, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	var document yaml.Node
	if err := decoder.Decode(&document); errors.Is(err, io.EOF) {
		return nil, errors.New("it is empty")
	} else if err != nil {
		if strings.Contains(err.Error(), "anchor") { // Its message repeats the name, which can be a secret that begins with *.
			return nil, errAnchor
		}
		return nil, errors.New(strings.TrimPrefix(err.Error(), "yaml: "))
	}
	if err := decoder.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return nil, errSeveral
	}
	value, err := valueOf(document.Content[0], 0)
	if err != nil {
		return nil, err
	}
	fields, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("it has to begin with fields, such as kind: question")
	}
	return fields, nil
}

func valueOf(node *yaml.Node, depth int) (any, error) {
	wrong := func(message string) error { return fmt.Errorf("line %d: %s", node.Line, message) }
	if depth > maxDepth {
		return nil, wrong("it is nested too deeply")
	}
	if node.Anchor != "" || node.Kind == yaml.AliasNode {
		return nil, wrong("anchors and aliases are not allowed. Write the value again")
	}
	switch node.Kind {
	case yaml.MappingNode:
		fields := make(map[string]any, len(node.Content)/2)
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode || key.Tag == "!!merge" {
				return nil, wrong("the name of a field has to be a text")
			}
			if _, twice := fields[key.Value]; twice {
				return nil, fmt.Errorf("line %d: %.63q is there twice", key.Line, key.Value)
			}
			value, err := valueOf(node.Content[i+1], depth+1)
			if err != nil {
				return nil, err
			}
			fields[key.Value] = value
		}
		return fields, nil
	case yaml.SequenceNode:
		items := make([]any, len(node.Content))
		for i, item := range node.Content {
			value, err := valueOf(item, depth+1)
			if err != nil {
				return nil, err
			}
			items[i] = value
		}
		return items, nil
	case yaml.ScalarNode:
		switch node.ShortTag() {
		case "!!null":
			return nil, nil
		case "!!bool":
			return node.Value == "true" || node.Value == "True" || node.Value == "TRUE", nil
		case "!!int", "!!float":
			if _, err := strconv.ParseFloat(node.Value, 64); err != nil || !json.Valid([]byte(node.Value)) {
				return nil, wrong("write the number in the usual way, such as 1200 or 0.5, or put a text in quotes")
			}
			return json.Number(node.Value), nil
		case "!!str", "!!timestamp": // A date is written as people write it.
			return node.Value, nil
		}
		return nil, wrong("this type is not known")
	case yaml.DocumentNode, yaml.AliasNode:
	}
	return nil, wrong("this is not known")
}

// count returns how many values there are in what parse returns.
func count(value any) int {
	n := 1
	switch v := value.(type) {
	case map[string]any:
		for _, item := range v {
			n += count(item)
		}
	case []any:
		for _, item := range v {
			n += count(item)
		}
	}
	return n
}

var ownText = reflect.TypeFor[encoding.TextUnmarshaler]()

// checkNames makes sure that each name is exactly that of a field.
func checkNames(value any, t reflect.Type) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if reflect.PointerTo(t).Implements(ownText) { // It is written as one text, such as a time.
		return nil
	}
	switch v := value.(type) {
	case map[string]any:
		types := map[string]reflect.Type{}
		if t.Kind() == reflect.Struct {
			typesOf(t, types)
		}
		for _, name := range sortedKeys(v) {
			next, known := types[name]
			if t.Kind() == reflect.Map {
				next, known = t.Elem(), true
			}
			if !known && t.Kind() == reflect.Struct {
				return fmt.Errorf("unknown field %.63q", name)
			}
			if known {
				if err := checkNames(v[name], next); err != nil {
					return err
				}
			}
		}
	case []any:
		if t.Kind() != reflect.Slice {
			return nil // Reading it says what is wrong.
		}
		for _, item := range v {
			if err := checkNames(item, t.Elem()); err != nil {
				return err
			}
		}
	}
	return nil
}

// read fills target with the fields of a file. A field that does not exist is an error: it would else be a setting that
// silently does nothing.
func read(fields map[string]any, target any) error {
	// encoding/json also takes a name with other letters for that of a field, such as Host, and then the last one wins.
	if err := checkNames(fields, reflect.TypeOf(target)); err != nil {
		return err
	}
	document, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("read a file: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(document))
	decoder.DisallowUnknownFields()
	err = decoder.Decode(target)
	if mistyped := new(json.UnmarshalTypeError); errors.As(err, &mistyped) {
		if mistyped.Type.Kind() == reflect.String {
			return fmt.Errorf("the field %s has to be a text. Put it in quotes", mistyped.Field)
		}
		return fmt.Errorf("the field %s cannot be a %s", mistyped.Field, mistyped.Value)
	}
	if err != nil {
		return errors.New(strings.TrimPrefix(err.Error(), "json: "))
	}
	return nil
}
