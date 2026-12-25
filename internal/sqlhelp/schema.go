package sqlhelp

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/catalog"
)

const (
	// maxComment is how much of a comment is sent, in characters.
	maxComment = 300
	// maxNames is how many of the tables that were left out are named.
	maxNames = 200
)

// selection says which tables a model hears of.
type selection struct {
	Sent  int `json:"tables_sent"`
	Total int `json:"tables_total"`
	// LeftOut are the names of those that did not fit, at most maxNames.
	LeftOut []string `json:"left_out"`
	// Incomplete means that the database has more tables than Plotgres reads.
	Incomplete bool `json:"incomplete,omitempty"`
}

// Why a table comes before others, the best first.
const (
	named   = iota // The SQL or the question has its name.
	linked         // It has a key to one of those, or they have one to it.
	similar        // The question has a word of its name or of a column.
	other
)

type candidate struct {
	schema string
	table  *catalog.Table
	rank   int
}

func (c candidate) name() string { return identifier(c.schema) + "." + identifier(c.table.Name) }

// describeSchema writes the tables that fit into this many bytes. The guide explains the order to people, so keep it simple.
func describeSchema(c *catalog.Catalog, text string, bytes int) (string, selection) {
	candidates := ranked(c, text)
	chosen := selection{Total: len(candidates), LeftOut: []string{}, Incomplete: c.Truncated}
	var b strings.Builder
	for _, t := range candidates {
		if described := describeTable(t); b.Len()+len(described) <= bytes {
			b.WriteString(described)
			chosen.Sent++
		} else if len(chosen.LeftOut) < maxNames {
			chosen.LeftOut = append(chosen.LeftOut, t.name())
		}
	}
	return strings.TrimSuffix(b.String(), "\n"), chosen
}

func ranked(c *catalog.Catalog, text string) []candidate {
	var all []candidate
	words := wordsOf(text)
	isNamed := map[catalog.TableName]bool{}
	for _, schema := range c.Schemas {
		for i := range schema.Tables {
			t := candidate{schema.Name, &schema.Tables[i], other}
			switch {
			case words[strings.ToLower(t.table.Name)]:
				t.rank = named
				isNamed[catalog.TableName{Schema: schema.Name, Name: t.table.Name}] = true
			case t.isSimilar(words):
				t.rank = similar
			}
			all = append(all, t)
		}
	}
	isLinked := map[catalog.TableName]bool{}
	for _, t := range all {
		for _, key := range t.table.ForeignKeys {
			from, to := catalog.TableName{Schema: t.schema, Name: t.table.Name}, catalog.TableName{Schema: key.References.Schema, Name: key.References.Table}
			if isNamed[from] {
				isLinked[to] = true
			}
			if isNamed[to] {
				isLinked[from] = true
			}
		}
	}
	for i, t := range all {
		if t.rank > linked && isLinked[catalog.TableName{Schema: t.schema, Name: t.table.Name}] {
			all[i].rank = linked
		}
	}
	slices.SortStableFunc(all, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.schema, b.schema), cmp.Compare(a.table.Name, b.table.Name))
	})
	return all
}

// wordsOf returns the names in a text, and the parts of each one. An s at the end makes no difference.
func wordsOf(text string) map[string]bool {
	words := map[string]bool{}
	for _, name := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		words[name] = true
		for _, part := range strings.Split(name, "_") {
			if utf8.RuneCountInString(part) > 2 {
				words[part], words[singular(part)], words[singular(part)+"s"] = true, true, true
			}
		}
	}
	return words
}

func singular(word string) string { return strings.TrimSuffix(word, "s") }

func (c candidate) isSimilar(words map[string]bool) bool {
	has := func(name string) bool {
		return slices.ContainsFunc(strings.Split(strings.ToLower(name), "_"), func(part string) bool {
			return utf8.RuneCountInString(part) > 2 && (words[part] || words[singular(part)])
		})
	}
	return has(c.table.Name) || slices.ContainsFunc(c.table.Columns, func(column catalog.Column) bool { return has(column.Name) })
}

// describeTable has names, types, keys and comments. The rest of a catalog stays here, also what looks harmless: the values
// that a type or a condition lists, the number of rows, and where a foreign table comes from.
func describeTable(c candidate) string {
	var b strings.Builder
	b.WriteString(strings.ReplaceAll(string(c.table.Kind), "_", " ") + " " + c.name() + comment(c.table.Comment) + "\n")
	for _, column := range c.table.Columns {
		b.WriteString("  " + identifier(column.Name) + " " + unmarked.Replace(column.Type))
		if !column.Nullable {
			b.WriteString(" not null")
		}
		b.WriteString(comment(column.Comment) + "\n")
	}
	if len(c.table.PrimaryKey) > 0 {
		b.WriteString("  primary key (" + identifiers(c.table.PrimaryKey) + ")\n")
	}
	for _, columns := range c.table.Unique {
		b.WriteString("  unique (" + identifiers(columns) + ")\n")
	}
	for _, key := range c.table.ForeignKeys {
		to := key.References
		b.WriteString("  foreign key (" + identifiers(key.Columns) + ") references " + identifier(to.Schema) + "." + identifier(to.Table) + " (" + identifiers(to.Columns) + ")\n")
	}
	return b.String()
}

// comment writes a comment as one string of JSON. So it cannot end its line, and has no < that could look like the end
// of the schema.
func comment(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	if letters := []rune(text); len(letters) > maxComment {
		text = string(letters[:maxComment]) + "…"
	}
	quoted, _ := json.Marshal(visible(text, "")) // A string can always be written.
	return " -- " + string(quoted)
}

var plainName = regexp.MustCompile(`^[a-z_][a-z0-9_$]*$`)

// identifier quotes a name where SQL needs it. Words that SQL reserves, such as order, are quoted too.
func identifier(name string) string {
	if plainName.MatchString(name) && !reserved[name] {
		return name
	}
	quoted := pgx.Identifier{name}.Sanitize()
	hides := func(r rune) bool { return r == '<' || r == '>' || unicode.IsControl(r) }
	if !strings.ContainsFunc(name, hides) {
		return quoted
	}
	// These could look like the end of the schema, or end the line. PostgreSQL also reads them as numbers.
	var b strings.Builder
	b.WriteString("U&")
	for _, r := range strings.ReplaceAll(quoted, `\`, `\\`) {
		if hides(r) {
			fmt.Fprintf(&b, `\%04X`, r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// unmarked is for the types, whose names PostgreSQL has quoted already.
var unmarked = strings.NewReplacer("<", " ", ">", " ", "\n", " ", "\r", " ")

func identifiers(names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = identifier(name)
	}
	return strings.Join(quoted, ", ")
}

// reserved are the keywords of PostgreSQL that need quotes as the name of a table or a column.
var reserved = setOf(`all analyse analyze and any array as asc asymmetric authorization binary both case cast check collate
		collation column concurrently constraint create cross current_catalog current_date current_role current_schema current_time
		current_timestamp current_user default deferrable desc distinct do else end except false fetch for foreign freeze from full
		grant group having ilike in initially inner intersect into is isnull join lateral leading left like limit localtime
		localtimestamp natural not notnull null offset on only or order outer overlaps placing primary references returning right
		select session_user similar some symmetric system_user table tablesample then to trailing true union unique user using
		variadic verbose when where window with`)

func setOf(words string) map[string]bool {
	set := map[string]bool{}
	for word := range strings.FieldsSeq(words) {
		set[word] = true
	}
	return set
}
