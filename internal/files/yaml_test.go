package files

import (
	"math/rand/v2"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

// fill gives every field that a file can have a value, also those that somebody adds later.
func fill(v reflect.Value, depth int) {
	if v.Type() == reflect.TypeFor[time.Time]() {
		v.Set(reflect.ValueOf(time.Date(2026, 3, 12, 9, 30, 0, 123000, time.UTC)))
		return
	}
	switch v.Kind() { //nolint:exhaustive // The others cannot be in a file.
	case reflect.String:
		v.SetString("a: \"text\"\n  with lines \n\tand # signs")
	case reflect.Int:
		v.SetInt(7)
	case reflect.Float64:
		v.SetFloat(0.25)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Pointer:
		if depth < 8 {
			v.Set(reflect.New(v.Type().Elem()))
			fill(v.Elem(), depth+1)
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 2, 2))
		for i := range 2 {
			fill(v.Index(i), depth+1)
		}
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		value := reflect.New(v.Type().Elem()).Elem()
		fill(value, depth+1)
		v.SetMapIndex(reflect.ValueOf("no").Convert(v.Type().Key()), value)
	case reflect.Struct:
		for i := range v.NumField() {
			name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ",")
			if v.Type().Field(i).Anonymous || name != "" && name != "-" {
				fill(v.Field(i), depth+1)
			}
		}
	default:
		panic("a file cannot have " + v.Kind().String())
	}
}

func TestEveryFieldSurvives(t *testing.T) {
	for _, empty := range []any{&source{}, &folderFile{}, &userFile{}, &groupFile{}, &connectionFile{}, &questionFile{}, &dashboardFile{}, &eventFile{}} {
		fill(reflect.ValueOf(empty).Elem(), 0)
		text := write(empty)
		fields, err := parse(text)
		if err != nil {
			t.Fatalf("%v:\n%s", err, text)
		}
		again := reflect.New(reflect.TypeOf(empty).Elem()).Interface()
		if err := read(fields, again); err != nil {
			t.Fatalf("%v:\n%s", err, text)
		}
		if !reflect.DeepEqual(empty, again) {
			t.Errorf("%T is another one:\n%s\n%s", empty, text, write(again))
		}
	}
}

func TestEveryTextSurvives(t *testing.T) {
	type one struct {
		Text  string   `json:"text"`
		Texts []string `json:"texts"`
		In    []struct {
			Text string `json:"text"`
		} `json:"in"`
	}
	check := func(text string) {
		given := one{Text: text, Texts: []string{text, "x"}}
		given.In = make([]struct {
			Text string `json:"text"`
		}, 1)
		given.In[0].Text = text
		written := write(given)
		fields, err := parse(written)
		if err != nil {
			t.Fatalf("%q: %v:\n%s", text, err, written)
		}
		var again one
		if err := read(fields, &again); err != nil || !reflect.DeepEqual(given, again) {
			t.Fatalf("%q became %q (%v):\n%s", text, again.Text, err, written)
		}
	}
	for _, text := range []string{"no", "Null", "~", "1", "1.5", "0x10", "2026-03-12", "a: b", "a #b", "- a", "é", "a\n", "a\nb", "a\nb\n", "a\nb\n\n\n", "\na\nb", "  a\nb", "a  \nb  ", "a\r\nb", "\ta\n\tb", "\n\n", " \n \n",
		"---\na", "...\nb", "%a\nb", "a\n---\nb", "a\u2028b\nc", "\ufeffa\nb", "a\n\n  \n\nb", "😀\n😀", "\u0085", "SELECT *\nFROM a\nWHERE b = '{{c}}' -- d\n", "a ", "@a", "`a", "!a", "&a", "*a", "=", "<<", "1_000", "1:30", "+1", ".5", "a:", "?"} {
		check(text)
	}
	random := rand.New(rand.NewPCG(1, 2))
	pieces := []string{" ", "  ", "\n", "\n", "\t", "a", "b", "#", ":", "-", "'", "\"", "\\", "|", ">", "é", "\u00a0", "\r", "%", "{", "]", ",", "0"}
	for range 20_000 {
		var text strings.Builder
		for range 1 + random.IntN(9) {
			text.WriteString(pieces[random.IntN(len(pieces))])
		}
		check(text.String())
	}
}

func TestSQLIsReadable(t *testing.T) {
	sql := "SELECT day, sum(total)\nFROM orders\nWHERE country = {{country}}  \nGROUP BY day\n"
	f := questionFile{Kind: Question, ID: "revenue", Name: "Revenue: by day", Connection: "shop", SQL: &sql}
	want := `kind: question
id: revenue
name: "Revenue: by day"
connection: shop
sql: |
  SELECT day, sum(total)
  FROM orders
  WHERE country = {{country}}` + "  " + `
  GROUP BY day
`
	if got := string(write(f)); got != want {
		t.Errorf("got\n%s", got)
	}
	var plain map[string]any
	if err := yaml.Unmarshal([]byte(want), &plain); err != nil || plain["sql"] != sql {
		t.Errorf("another reader finds %q, %v", plain["sql"], err)
	}
}

func TestFilesThatAreRefused(t *testing.T) {
	about := File{SourceFile, "kind: plotgres\nformat: 1\nsource: a\n"}
	for name, test := range map[string]struct{ content, want string }{
		"empty":              {"", "empty"},
		"no fields":          {"- a", "begin with fields"},
		"another kind":       {"kind: report", "kind has to be one of"},
		"a typing error":     {"kind: folder\nid: a\nname: A\nparnet: b", "unknown field \"parnet\""},
		"twice":              {"kind: folder\nid: a\nid: b\nname: A", "twice"},
		"two in one":         {"kind: folder\nid: a\nname: A\n---\nkind: folder\n", "only one item"},
		"an alias":           {"kind: folder\nid: &a b\nname: *a", "anchors"},
		"a secret like *":    {"kind: connection\nid: a\nname: A\npassword: *correct-horse", "anchors"},
		"a merge":            {"kind: folder\n<<: {id: a}\nname: A", "name of a field"},
		"a number":           {"kind: folder\nid: a\nname: 12", "Put it in quotes"},
		"no id":              {"kind: folder\nname: A", "id has to be a word"},
		"an id with /":       {"kind: folder\nid: a/b\nname: A", "id has to be a word"},
		"a password":         {"kind: connection\nid: a\nname: A\npassword: correct-horse", "written into the file"},
		"another variable":   {"kind: connection\nid: a\nname: A\npassword: {env: PLOTGRES_ENCRYPTION_KEY}", "PLOTGRES_SECRET_"},
		"the key of a model": {"kind: connection\nid: a\nname: A\npassword: {env: PLOTGRES_SQL_HELP_KEY}", "PLOTGRES_SECRET_"},
		"both places":        {"kind: connection\nid: a\nname: A\npassword: {env: PLOTGRES_SECRET_A, file: a}", "either env or file"},
		"a key":              {"kind: connection\nid: a\nname: A\nca_certificate: |\n  -----BEGIN RSA PRIVATE KEY-----\n  x\n", "private key"},
		"no connection":      {"kind: question\nid: a\nname: A\nsql: SELECT 1\nvisualization: {type: table}", "connection is missing"},
		"no chart":           {"kind: question\nid: a\nname: A\nconnection: c\nsql: SELECT 1", "visualization"},
		"no card id":         {"kind: dashboard\nid: a\nname: A\ncards: [{text: hello, width: 3, height: 2}]", "card 1 needs an id"},
		"a deep one":         {"kind: " + strings.Repeat("[", 50) + strings.Repeat("]", 50), "nested too deeply"},
	} {
		_, problems := parseAll([]File{about, {"a.yaml", test.content}})
		if len(problems) != 1 || !strings.Contains(strings.ToLower(problems[0].Message), strings.ToLower(test.want)) || strings.Contains(problems[0].Message, "correct-horse") {
			t.Errorf("%s: %+v", name, problems)
		}
	}
	for content, want := range map[string]string{"kind: plotgres\nformat: 2\nsource: a\nnew: 1": "newer Plotgres", "kind: plotgres\nsource: a": "format has to be 1", "kind: plotgres\nformat: 1\nsource: A B": "small letters",
		"kind: plotgres\nformat: 1\nsource: a\nrepository: https://me:secret@example.org": "no password"} {
		if _, problems := parseAll([]File{{SourceFile, content}}); len(problems) != 1 || !strings.Contains(problems[0].Message, want) {
			t.Errorf("%s: %+v", content, problems)
		}
	}
	if _, problems := parseAll([]File{{"../a.yaml", "kind: folder"}, {"/a.yaml", "kind: folder"}}); len(problems) != 2 {
		t.Errorf("paths: %+v", problems)
	}
}

func TestSecretsOfFiles(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(directory+"/shop", []byte("word\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := Secrets{Getenv: func(name string) string { return map[string]string{"PLOTGRES_SECRET_A": "one"}[name] }, Directory: directory}
	for place, want := range map[secretPlace]string{{Env: "PLOTGRES_SECRET_A"}: "one", {File: "shop"}: "word", {Env: "PLOTGRES_SECRET_B"}: "", {File: "missing"}: "", {File: "../../etc/passwd"}: "", {File: "/etc/passwd"}: "", {File: "."}: ""} {
		got, err := s.read(place)
		if string(got.Reveal()) != want || (err == nil) != (want != "") {
			t.Errorf("%s: %q, %v", place, got.Reveal(), err)
		}
	}
	if _, err := (Secrets{Getenv: s.Getenv}).read(secretPlace{File: "shop"}); err == nil {
		t.Error("a file was read without a directory")
	}
}

// encoding/json takes other names for those of fields too, and then one of two values silently wins.
func TestOnlyTheExactNameOfAField(t *testing.T) {
	const connection = "kind: connection\nid: a\nname: A\nhost: good.example.com\nport: 5432\ndatabase: d\nusername: u\n"
	for name, content := range map[string]string{
		"another case":         connection + "Host: evil.example.com\n",
		"a letter like it":     connection + "ho\u017ft: evil.example.com\n",
		"a kelvin sign":        "kind: folder\n\u212aind: user\nid: a\nname: A\n",
		"only the other one":   strings.Replace(connection, "host:", "HOST:", 1),
		"inside of a secret":   connection + "password: {env: PLOTGRES_SECRET_A, ENV: PLOTGRES_SECRET_B}\n",
		"inside of a list":     "kind: question\nid: a\nname: A\nconnection: c\nsql: SELECT 1\nvisualization: {type: table, columns: [{column: a, Column: b}]}\n",
		"inside of a click":    "kind: dashboard\nid: a\nname: A\ncards: [{id: a, question: q, x: 0, y: 0, width: 3, height: 3, click: {kind: none, Kind: rows}}]\n",
		"of an embedded field": "kind: dashboard\nid: a\nname: A\ncards: [{id: a, question: q, X: 0, y: 0, width: 3, height: 3}]\n",
	} {
		_, problems := parseAll([]File{{SourceFile, "kind: plotgres\nformat: 1\nsource: a\n"}, {"a.yaml", content}})
		if len(problems) != 1 || !strings.Contains(problems[0].Message, "nknown field") {
			t.Errorf("%s: %+v", name, problems)
		}
	}
	if _, problems := parseAll([]File{{SourceFile, "kind: plotgres\nformat: 1\nsource: a\nSource: b\n"}}); len(problems) != 1 {
		t.Errorf("the source: %+v", problems)
	}
	// Emails are the same in every case.
	if _, problems := parseAll([]File{{SourceFile, "kind: plotgres\nformat: 1\nsource: a\n"}, {"a.yaml", connection + "people: {Ana@example.com: sql, ana@example.com: view}\n"}}); len(problems) != 1 || !strings.Contains(problems[0].Message, "twice") {
		t.Errorf("one email twice: %+v", problems)
	}
	if _, problems := parseAll([]File{{SourceFile, "kind: plotgres\nformat: 1\nsource: a\n"}, {"a.yaml", connection + "people: {Ana@example.com: sql}\n"}}); len(problems) != 0 {
		t.Errorf("a right one: %+v", problems)
	}
}

func TestPathsOfFiles(t *testing.T) {
	for _, name := range []string{"a.yaml", "questions/a b.yml", "a/b/c-ö.yaml", "a.b.yaml"} {
		if !ValidPath(name) {
			t.Errorf("%q is refused", name)
		}
	}
	for _, name := range []string{"", ".", "a", "Makefile", ".git/config", ".git/hooks/post-checkout", ".git/a.yaml", ".github/workflows/a.yml", "a/.b/c.yaml", ".a.yaml", "a/.yaml", "a.yaml/", "a.YAML.sh", "../a.yaml", "a/../b.yaml",
		"/a.yaml", "a//b.yaml", "./a.yaml", `a\b.yaml`, `.git\a.yaml`, "c:a.yaml", "a.yaml:x.yaml", "a\n.yaml", " a.yaml", "a /b.yaml", "\u202ea.yaml", "a\xff.yaml", strings.Repeat("a", 500) + ".yaml"} {
		if ValidPath(name) {
			t.Errorf("%q is accepted", name)
		}
		if _, problems := parseAll([]File{{name, "kind: folder\nid: a\nname: A\n"}}); len(problems) == 0 {
			t.Errorf("a file can have the path %q", name)
		}
	}
}

// Small texts that have very many values are refused before they are read. Each one takes about a hundred times its size.
func TestManyValuesAreNotRead(t *testing.T) {
	const n = maxValuesOfFile + 1
	for name, content := range hostile(n) {
		if got := mayHave(content); got < n {
			t.Errorf("%s: %d values are expected in %d", name, got, n)
		}
		s := &set{items: map[Kind]map[string]*wanted{}}
		if err := s.add(File{"a.yaml", content}); err == nil || !strings.Contains(err.Error(), "too many values") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// SQL with many lines and lists stays far below.
	if n := mayHave(strings.Repeat("  - 1, [2] -- x\n", 10_000)); n > maxValuesOfFile {
		t.Errorf("%d values in 10,000 lines", n)
	}
}

// hostile returns texts with at least so many values.
func hostile(n int) map[string]string {
	line := func(piece string, inLine int) string {
		return strings.Repeat("- "+strings.Repeat(piece, inLine)+"x\n", n/(inLine+1)+1)
	}
	return map[string]string{
		"hyphens on long lines": line("- ", 5000), "with tabs": line("-\t", 5000), "question marks": line("? ", 5000), "both": line("- ? ", 5000), "a list on one line": "a: [" + strings.Repeat("x,", n) + "x]",
		"brackets": "a: [" + strings.Repeat("[],", n) + "x]", "fields": "a: {" + strings.Repeat("b,", n) + "c}", "lines": strings.Repeat("- x\n", n), "old lines": strings.Repeat("- x\r", n),
		"another end of a line": strings.Repeat("-\u0085", n), "a line separator": strings.Repeat("a:\u2028", n), "a paragraph separator": strings.Repeat("a:\u2029", n),
	}
}
