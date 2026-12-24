package parameters

import "testing"

func TestShape(t *testing.T) {
	t.Parallel()
	shape := func(sql, signed string) string {
		template, err := Parse(sql)
		if err != nil {
			t.Fatal(err)
		}
		return template.Shape(func(name string) string {
			if name == signed {
				return "it"
			}
			return "other"
		})
	}
	const sql, signed = "SELECT a FROM t WHERE c = {{c}} AND d = {{d}}", "c"
	before := shape(sql, signed)
	for _, c := range []struct {
		sql, signed string
		same        bool
	}{
		{"SELECT a -- the first\n FROM  t\nWHERE c = {{ c }} AND /* {{x}} */ d = {{d}} ", "c", true},
		{"SELECT a FROM t WHERE c = {{client}} AND d = {{e}}", "client", true},
		{"SELECT a FROM t WHERE c = {{d}} AND d = {{c}}", "c", false},
		{"SELECT a FROM t WHERE region = {{c}} AND d = {{d}}", "c", false},
		{"SELECT a FROM t WHERE c = {{c}} OR d = {{d}}", "c", false},
		{"SELECT a FROM t WHERE c = '{{c}}' AND d = {{d}}", "c", false},
		{"SELECT a FROM t WHERE \"C\" = {{c}} AND d = {{d}}", "c", false},
	} {
		if got := shape(c.sql, c.signed); (got == before) != c.same {
			t.Errorf("%s\n%s\n%s", c.sql, got, before)
		}
	}
	if a, b := shape("SELECT ' a  b'", ""), shape("SELECT ' a b'", ""); a == b {
		t.Error("spaces in a text count")
	}
}
