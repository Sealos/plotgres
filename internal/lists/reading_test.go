package lists

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/parameters"
)

// show writes what was read: the types, and the rows with | between the values.
func show(f *Reading) string {
	var out strings.Builder
	for i, c := range f.Columns {
		if i > 0 {
			out.WriteString(", ")
		}
		fmt.Fprintf(&out, "%s %s", c.Name, c.Type)
	}
	for _, row := range f.Rows {
		out.WriteString(" / ")
		for i, value := range row {
			if i > 0 {
				out.WriteString("|")
			}
			if value == nil {
				out.WriteString("-")
			} else {
				out.WriteString(*value)
			}
		}
	}
	for _, p := range f.Problems {
		fmt.Fprintf(&out, " ! %d %s: %s %s", p.Row, p.Column, p.Value, p.Message)
	}
	return out.String()
}

func TestRead(t *testing.T) {
	yes, no := true, false
	column := func(types ...parameters.Type) (columns []Column) {
		for _, t := range types {
			columns = append(columns, Column{Type: t})
		}
		return columns
	}
	for name, test := range map[string]struct {
		in   Pasted
		want string
	}{
		"customer numbers":         {Pasted{Text: "10023\n10024\r\n\n10031\n"}, "column_1 integer / 10023 / 10024 / 10031"},
		"names above":              {Pasted{Text: "Kunde\tZiel\n1\t2,5\n2\t"}, "Kunde integer, Ziel number / 1|2.5 / 2|-"},
		"postal codes":             {Pasted{Text: "plz\n01067\n80331"}, "plz text / 01067 / 80331"},
		"one text column":          {Pasted{Text: "Müller, Hans\nMeier, Eva"}, "column_1 text / Müller, Hans / Meier, Eva"},
		"one text column with one": {Pasted{Text: "Name\nMeier", Header: &yes}, "Name text / Meier"},
		"decimals in one column":   {Pasted{Text: "1,5\n2,5"}, "column_1 number / 1.5 / 2.5"},

		"German numbers":           {Pasted{Text: "Betrag\n1.234,50\n-0,5\n1.234\n12"}, "Betrag number / 1234.50 / -0.5 / 1234 / 12"},
		"English numbers":          {Pasted{Text: "amount\n1,234.50\n1,234"}, "amount number / 1234.50 / 1234"},
		"Swedish numbers":          {Pasted{Text: "Belopp\n1\u00a0234,50\n−12\u00a0000"}, "Belopp number / 1234.50 / -12000"},
		"Swiss numbers":            {Pasted{Text: "Betrag\n1'234.50\n12’000"}, "Betrag number / 1234.50 / 12000"},
		"millions":                 {Pasted{Text: "n\n1.234.567\n1.000"}, "n integer / 1234567 / 1000"},
		"not a group":              {Pasted{Text: "n\n0.123\n1234.567"}, "n number / 0.123 / 1234.567"},
		"a number that is unclear": {Pasted{Text: "n\n1.234\n5"}, "n number / - / 5 ! 2 n: 1.234 can mean 1.234 or 1234. Choose how numbers are written"},
		"which somebody clears up": {Pasted{Text: "n\n1.234\n5", Numbers: WithComma}, "n integer / 1234 / 5"},
		"or in the other way":      {Pasted{Text: "n\n1.234\n5", Numbers: WithPoint}, "n number / 1.234 / 5"},
		"two ways in two columns":  {Pasted{Text: "m\tn\tx\n12.2026\t1,5\t7"}, "m number, n number, x integer / -|-|7 ! 2 m: 12.2026 is written in another way than numbers in another column. Choose how numbers are written ! 2 n: 1,5 is written in another way than numbers in another column. Choose how numbers are written"},
		"of which one is chosen":   {Pasted{Text: "m\tn\n12.2026\t1,5", Numbers: WithComma}, "m text, n number / 12.2026|1.5"},
		"which another one shows":  {Pasted{Text: "a\tb\n1.234\t0,5"}, "a number, b number / 1234|0.5"},
		"two ways in one column":   {Pasted{Text: "n\n1.5\n1,5"}, "n text / 1.5 / 1,5"},
		"two ways as numbers":      {Pasted{Text: "n\n1.5\n1,5", Columns: column(parameters.Number), Numbers: WithPoint}, "n number / 1.5 / - ! 3 n: 1,5 is not a number"},
		"hidden digits":            {Pasted{Text: "n\n1,23E+05"}, "n text / 1,23E+05"},
		"a phone number":           {Pasted{Text: "n\n+49 89 123"}, "n text / +49 89 123"},
		"a longer address":         {Pasted{Text: "ip\tn\n192.168.100.200\t1,234"}, "ip text, n number / 192.168.100.200|- ! 2 n: 1,234 can mean 1234 or 1.234. Choose how numbers are written"},
		"an address":               {Pasted{Text: "n\n10.0.0.1"}, "n text / 10.0.0.1"},
		"a currency":               {Pasted{Text: "n\n12,50 €", Columns: column(parameters.Number)}, "n number / - ! 2 n: 12,50 € is not a number"},
		"too large":                {Pasted{Text: "n\n12345678901234567890"}, "n number / 12345678901234567890"},
		"zeros in front":           {Pasted{Text: "n\n007", Columns: column(parameters.Integer)}, "n integer / - ! 2 n: 007 begins with a zero, which a number loses. Keep the column as text"},
		"decimals as whole":        {Pasted{Text: "n\n1,5", Columns: column(parameters.Integer)}, "n integer / - ! 2 n: 1,5 has decimals, so it is not a whole number"},

		"German days":             {Pasted{Text: "Tag\n24.12.2026\n1.2.2026"}, "Tag date / 2026-12-24 / 2026-02-01"},
		"Swedish days":            {Pasted{Text: "Dag\n2026-12-24"}, "Dag date / 2026-12-24"},
		"days that show it":       {Pasted{Text: "d\n03/04/2026\n24/12/2026"}, "d date / 2026-04-03 / 2026-12-24"},
		"months that show it":     {Pasted{Text: "d\n03/04/2026\n12/24/2026"}, "d date / 2026-03-04 / 2026-12-24"},
		"a day that is unclear":   {Pasted{Text: "d\n03/04/2026\n05/05/2026"}, "d date / - / 2026-05-05 ! 2 d: 03/04/2026 can mean 2026-04-03 or 2026-03-04. Choose how days are written"},
		"days in two ways":        {Pasted{Text: "a\tb\n24/12/2026\t12/24/2026"}, "a date, b date / -|- ! 2 a: 24/12/2026 is written in another way than days in another column. Choose how days are written ! 2 b: 12/24/2026 is written in another way than days in another column. Choose how days are written"},
		"which is cleared up":     {Pasted{Text: "d\n03/04/2026", Days: MonthFirst}, "d date / 2026-03-04"},
		"a day that is not there": {Pasted{Text: "d\n31.02.2026"}, "d text / 31.02.2026"},
		"a year of two digits":    {Pasted{Text: "d\n24.12.26", Columns: column(parameters.Date)}, "d date / - ! 2 d: 24.12.26 is not a day, such as 2026-12-24 or 24.12.2026"},
		"times":                   {Pasted{Text: "t\n24.12.2026 18:30\n24.12.2026"}, "t timestamp / 2026-12-24 18:30:00 / 2026-12-24 00:00:00"},
		"half days":               {Pasted{Text: "t\n12/24/2026 12:05 AM\n12/24/2026, 3:05 pm"}, "t timestamp / 2026-12-24 00:05:00 / 2026-12-24 15:05:00"},
		"a time with a zone":      {Pasted{Text: "t\n2026-12-24T18:30:00Z"}, "t text / 2026-12-24T18:30:00Z"},

		"yes and no":            {Pasted{Text: "aktiv\nJA\nnein\n"}, "aktiv boolean / true / false"},
		"of a spreadsheet":      {Pasted{Text: "x\nSANT\nFALSKT"}, "x boolean / true / false"},
		"Norway":                {Pasted{Text: "land\nNO\nNO", Header: &yes}, "land text / NO / NO"},
		"not yes or no":         {Pasted{Text: "x\nmaybe", Columns: column(parameters.Boolean), Header: &yes}, "x boolean / - ! 2 x: maybe is not yes or no"},
		"No is a name":          {Pasted{Text: "No\tJa\n1\tja\n2\tnein"}, "No integer, Ja boolean / 1|true / 2|false"},
		"text stays":            {Pasted{Text: "a\tb\n x \tNULL\n\t{1}"}, "a text, b text /  x |NULL / -|{1}"},
		"cells with quotes":     {Pasted{Text: "a\tb\n\"x\ny\"\t5\" pipe\n\"two \"\"\"\t\"Big\" one"}, "a text, b text / x\ny|5\" pipe / two \"|\"Big\" one"},
		"a file":                {Pasted{Text: "\ufeffid;name\n1;\"a;b\"\n2;c\n", IsFile: true}, "id integer, name text / 1|a;b / 2|c"},
		"with commas":           {Pasted{Text: "id,name\n1,x\n", IsFile: true}, "id integer, name text / 1|x"},
		"a file of decimals":    {Pasted{Text: "betrag\n1,5\n2,5\n", IsFile: true}, "betrag number / 1.5 / 2.5"},
		"a quote in two rows":   {Pasted{Text: "\"Alpha\t1\nBeta 12\"\t2"}, "column_1 text, column_2 integer / \"Alpha|1 / Beta 12\"|2"},
		"a quote in one column": {Pasted{Text: "Product\n\"Big\" Tom", Header: &yes}, "Product text / \"Big\" Tom"},
		"one number or two":     {Pasted{Text: "1,50\n2,05", IsFile: true}, "column_1 integer, column_2 text / 1|50 / 2|05 ! 1 column_1: 1,50 can be one number or two cells. Choose what separates the cells"},
		"one number":            {Pasted{Text: "1,50\n2,05", IsFile: true, Separator: Nothing}, "column_1 number / 1.50 / 2.05"},
		"names with quotes":     {Pasted{Text: "Kunde's Nr\ta\\b\n1\t2", Header: &yes}, "Kunde’s Nr integer, a/b integer / 1|2"},
		"names that repeat":     {Pasted{Text: "Amount\tAmount\n1\t2", Header: &yes}, "Amount integer, Amount_2 integer / 1|2"},
		"chosen separator":      {Pasted{Text: "a,b\n1,2", Separator: Comma}, "a integer, b integer / 1|2"},
		"no names":              {Pasted{Text: "a\tb\nc\td", Header: &no}, "column_1 text, column_2 text / a|b / c|d"},
		"empty columns":         {Pasted{Text: "a\tb\t\t\n1\t2\t\t"}, "a integer, b integer / 1|2"},
		"another name":          {Pasted{Text: "a\n1", Columns: []Column{{Name: "id"}}}, "id integer / 1"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Read(test.in)
			if err != nil {
				t.Fatal(err)
			}
			if show(got) != test.want {
				t.Errorf("got  %s\nwant %s", show(got), test.want)
			}
			if (got.Err() != nil) != strings.Contains(test.want, " ! ") {
				t.Errorf("Err: %v", got.Err())
			}
		})
	}
}

func TestReadRefuses(t *testing.T) {
	for name, test := range map[string]struct {
		in   Pasted
		want string
	}{
		"nothing":          {Pasted{Text: " \n\t\n"}, "Paste some cells first."},
		"only names":       {Pasted{Text: "a\tb\n", Header: new(true)}, "no row below"},
		"rows":             {Pasted{Text: strings.Repeat("1\n", MaxRows+1)}, "at most 2000 rows. This one has 2001"},
		"columns":          {Pasted{Text: strings.Repeat("x\t", MaxColumns) + "x"}, "at most 20 columns. This one has 21"},
		"size":             {Pasted{Text: strings.Repeat(strings.Repeat("x", 300)+"\n", MaxRows)}, "at most 490 kB"},
		"one cell":         {Pasted{Text: "1\n" + strings.Repeat("x", maxCellBytes+1)}, "Row 2 has a cell"},
		"the same name":    {Pasted{Text: "1\t2", Columns: []Column{{Name: "a"}, {Name: "a"}}}, "Two columns are called a"},
		"a long name":      {Pasted{Text: "a\n1", Columns: []Column{{Name: strings.Repeat("ü", 32)}}}, "too long"},
		"a line in a name": {Pasted{Text: "a\n1", Columns: []Column{{Name: "a\nb"}}}, "cannot have an apostrophe, a backslash or a line break"},
		"an apostrophe":    {Pasted{Text: "a\n1", Columns: []Column{{Name: "it's"}}}, "cannot have an apostrophe"},
		"a backslash":      {Pasted{Text: "a\n1", Columns: []Column{{Name: `a\b`}}}, "cannot have an apostrophe"},
		"an open quote":    {Pasted{Text: "a;b\n1;\"x\n2;y", Separator: Semicolon}, "Row 2 has a quote"},
		"an unknown type":  {Pasted{Text: "a\n1", Columns: []Column{{Type: "uuid"}}}, "must be text"},
		"no text":          {Pasted{Text: "a\x00b"}, "cannot be read"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Read(test.in); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got %v, want %q", err, test.want)
			}
		})
	}
}

// What is wrong with a value can get into a log, so the error that refuses a list does not have it.
func TestErrorHasNoValue(t *testing.T) {
	found, err := Read(Pasted{Text: "n\n1\nsecret", Columns: []Column{{Type: parameters.Integer}}, Header: new(true)})
	if err != nil {
		t.Fatal(err)
	}
	if err := found.Err(); err == nil || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "row 3 of the column n") {
		t.Errorf("got %v", err)
	}
}

func TestIsUnique(t *testing.T) {
	column := func(values ...string) (cells []*string) {
		for _, value := range values {
			if value == "" {
				cells = append(cells, nil)
				continue
			}
			cells = append(cells, &value)
		}
		return cells
	}
	for _, test := range []struct {
		t    parameters.Type
		of   []*string
		want bool
	}{
		{parameters.Number, column("1", "1.5", "10", "100"), true}, {parameters.Number, column("1.50", "1.5"), false}, {parameters.Number, column("1.0", "1"), false},
		{parameters.Number, column("-0.0", "0"), false}, {parameters.Text, column("1.0", "1", "", ""), true}, {parameters.Text, column("a", "a"), false},
	} {
		if got := isUnique(test.t, test.of); got != test.want {
			t.Errorf("%s %d: %t", test.t, len(test.of), got)
		}
	}
}
