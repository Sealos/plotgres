package foreign

import (
	"errors"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/server"
)

func messageOf(t *testing.T, err error) string {
	t.Helper()
	known := new(server.APIError)
	if !errors.As(err, &known) {
		t.Fatalf("%v is no error for people", err)
	}
	return known.Message
}

func TestInvisibleCharacters(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"orders\u200b":          "Character 7 of “orders⟨U+200B⟩” is invisible (U+200B)",
		"\ufefforders":          "Character 1 of “⟨U+FEFF⟩orders” is invisible (U+FEFF)",
		"Größe\u00ad x":         "Character 6 of “Größe⟨U+00AD⟩ x” is invisible (U+00AD)",
		"a\u202eb":              "Character 2 of ",
		"a\u2060b":              "Character 2 of ",
		"a\nb":                  "Character 2 of “a⟨U+000A⟩b” is invisible (U+000A)",
		"a\u2028b":              "Character 2 of ",
		"a\u00a0b":              "Character 2 of ", // It looks like a space.
		"a\u3164b":              "Character 2 of ", // A letter without a form.
		"a\ufe0fb":              "Character 2 of ",
		"a\U000e0041b":          "Character 2 of ",
		"":                      "1 to 63 bytes",
		strings.Repeat("ü", 32): "1 to 63 bytes",
	} {
		if got := messageOf(t, checkName("schemas", name)); !strings.Contains(got, want) {
			t.Errorf("%q: %s", name, got)
		}
	}
	for _, name := range []string{"orders", "My orders", `Wünsche's "2025"`, "注文", "طلبات", "e\u0301"} {
		if err := checkName("schemas", name); err != nil {
			t.Errorf("%q is refused: %v", name, err)
		}
	}
}

func TestTablesThatCollide(t *testing.T) {
	t.Parallel()
	setup := func(schemas ...Schema) Setup {
		return Setup{Host: "db", Port: 5432, Database: "x", TLSMode: pgdial.TLSDisable, Server: "x", LocalSchema: "x", Schemas: schemas}
	}
	if got := messageOf(t, setup(Schema{"public", []string{"a", "b", "a"}}).validate()); got != "The table a of public is there twice." {
		t.Error(got)
	}
	got := messageOf(t, setup(Schema{"public", []string{"a"}}, Schema{"old", []string{"a"}}).validate())
	if !strings.Contains(got, "Both public and old have a table a") || !strings.Contains(got, "gets a user of its own") {
		t.Error(got)
	}
}

// The longest names still fit, because PostgreSQL would cut them and then find others.
func TestNamesOfUsersFit(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("abcdefghi_", 6)
	s := Setup{Code: "abcdefgh12345678", Server: long}
	s.complete(long)
	for _, name := range []string{s.RemoteRole, s.owner()} {
		if len(name) > maxNameBytes || !strings.Contains(name, s.Code) {
			t.Errorf("%s has %d bytes", name, len(name))
		}
	}
}

func TestAdviceOfTheCheck(t *testing.T) {
	t.Parallel()
	good := Server{verified: true, limitsConnecting: true, estimates: true}
	for name, test := range map[string]struct {
		change        func(*Server, *facts)
		message       string
		advice, never string
	}{
		"USAGE":     {func(s *Server, _ *facts) { s.showsPassword = true }, "has USAGE", "REVOKE USAGE", ""},
		"superuser": {func(s *Server, f *facts) { s.showsPassword, s.ownsIt, f.superuser = true, true, true }, "is a superuser", "Use another user", "Run REVOKE"},
		"owner":     {func(s *Server, _ *facts) { s.showsPassword, s.ownsIt = true, true }, "rights of the owner", "OWNER TO", "Run REVOKE"},
		"no time limit": {func(s *Server, _ *facts) { s.limitsConnecting = false }, "machine or the network to it is gone",
			"only its PostgreSQL does not answer, no such setting helps", ""},
		"unknown rows":            {func(s *Server, _ *facts) { s.uncounted = `"a".b` }, "does not know how many rows", `ANALYZE "a".b;`, "as a whole"},
		"many unknown rows":       {func(s *Server, _ *facts) { s.uncounted, s.moreUncounted = `"a".b`, 3 }, "does not know how many rows", "Then check again, for the other 3 tables.", ""},
		"unknown rows, before 16": {func(s *Server, f *facts) { s.uncounted, f.version = `"a".b`, 150000 }, "does not know how many rows", "as a whole", ""},
		"unmapped owner":          {func(s *Server, _ *facts) { s.unmapped, s.uncounted = "boss", "a.b" }, "boss owns foreign tables", "Give the tables an owner", "ANALYZE a.b"},
	} {
		server, f, r := good, facts{role: "reader", version: 180000}, Report{}
		test.change(&server, &f)
		r.settings(server, f)
		if len(r.Findings) != 1 {
			t.Errorf("%s: %+v", name, r.Findings)
			continue
		}
		found := r.Findings[0]
		if !strings.Contains(found.Message, test.message) || !strings.Contains(found.Advice, test.advice) || test.never != "" && strings.Contains(found.Advice, test.never) {
			t.Errorf("%s: %+v", name, found)
		}
	}
}
