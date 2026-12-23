package schema

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgproto3"
)

func TestCheck(t *testing.T) {
	for _, name := range []string{"plotgres", "bi", `My "BI" data`, "O'Neil", "Größe", "a.b", "$1", "Public", strings.Repeat("a", 63)} {
		if err := Check(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	for name, want := range map[string]string{
		"": "empty", "  ": "empty", "pg_catalog": "pg_", "pg_bi": "pg_", "information_schema": "of its own", "public": "of its own",
		strings.Repeat("a", 64): "63 bytes", strings.Repeat("ö", 32): "63 bytes", " bi": "space", "bi ": "space", "a\nb": "control", "a\xff": "text", "a$$b": "$$",
	} {
		if err := Check(name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", name, err, want)
		}
	}
}

func TestLockKeysDiffer(t *testing.T) {
	// Version 0.1 has this one.
	if got := LockKey("plotgres"); got != 0x706c6f7467726573 {
		t.Errorf("the default has the key %x", got)
	}
	// Later versions must make the same.
	if got := LockKey("bi"); got != -2456991656701848695 || got == LockKey("Bi") || got == LockKey(Default) {
		t.Errorf("bi has the key %d", got)
	}
}

func TestRename(t *testing.T) {
	r := newRenamer(`My "BI" isn't`)
	const quoted, inLiteral = `"My ""BI"" isn't"`, `"My ""BI"" isn''t"`
	for sql, want := range map[string]string{
		"SELECT 1":                                          "SELECT 1",
		"SELECT * FROM plotgres.users u":                    "SELECT * FROM " + quoted + ".users u",
		"SELECT plotgres.users.id,plotgres.f(1)":            "SELECT " + quoted + ".users.id," + quoted + ".f(1)",
		`COPY "plotgres"."users" ("plotgres.a") FROM STDIN`: `COPY ` + quoted + `."users" ("plotgres.a") FROM STDIN`,
		"CREATE SCHEMA plotgres;":                           "CREATE SCHEMA " + quoted + ";",
		"ALTER SCHEMA plotgres_old RENAME TO x":             "ALTER SCHEMA plotgres_old RENAME TO x",
		"SELECT my_plotgres.a":                              "SELECT my_plotgres.a",
		"SELECT to_regclass('plotgres.users')":              "SELECT to_regclass('" + inLiteral + ".users')",
		"DO $$ BEGIN PERFORM to_regnamespace('plotgres'); CREATE SCHEMA plotgres; END $$": "DO $$ BEGIN PERFORM to_regnamespace('" + inLiteral + "'); CREATE SCHEMA " + quoted + "; END $$",
		"SELECT hashtextextended('plotgres isn''t ' || $1, 0)":                            "SELECT hashtextextended('" + inLiteral + " isn''t ' || $1, 0)",
		"SELECT pg_advisory_xact_lock(7), pg_try_advisory_lock_shared(8), pg_advisory_unlock(9)": "SELECT pg_advisory_xact_lock(hashtextextended('" + inLiteral +
			" lock 7', 0)), pg_try_advisory_lock_shared(hashtextextended('" + inLiteral + " lock 8', 0)), pg_advisory_unlock(hashtextextended('" + inLiteral + " lock 9', 0))",
		"SELECT pg_advisory_xact_lock($1), pg_advisory_xact_lock( 7 ), 'pg_advisory_xact_lock(7)'": "SELECT pg_advisory_xact_lock($1), pg_advisory_xact_lock( 7 ), 'pg_advisory_xact_lock(7)'",
		// How pgx writes values in the simple protocol.
		"SELECT to_regclass( 'plotgres.users' ), 'it''s plotgres.users', plotgres.a": "SELECT to_regclass( 'plotgres.users' ), 'it''s plotgres.users', " + quoted + ".a",
		"SELECT 1 -- plotgres.a isn't\n, plotgres.b":                                 "SELECT 1 -- plotgres.a isn't\n, " + quoted + ".b",
		"SELECT 1 /* plotgres.a isn't\n */, plotgres.b":                              "SELECT 1 /* plotgres.a isn't\n */, " + quoted + ".b",
		`SELECT "to_regclass('plotgres.a')", plotgres.b`:                             `SELECT "to_regclass('plotgres.a')", ` + quoted + ".b",
	} {
		if got := r.rename(sql); got != want {
			t.Errorf("%s\n gives %s\n  want %s", sql, got, want)
		}
	}
}

func TestDefaultNameChangesNothing(t *testing.T) {
	config, err := pgx.ParseConfig("postgres://localhost/x")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	Use(config, Default)
	frontend := config.BuildFrontend(nil, &out)
	frontend.SendQuery(&pgproto3.Query{String: "SELECT plotgres.a"})
	if err := frontend.Flush(); err != nil {
		t.Fatal(err)
	}
	if config.Tracer != nil || !strings.Contains(out.String(), "SELECT plotgres.a\x00") {
		t.Errorf("tracer %v, message %q", config.Tracer, out.String())
	}
}

func TestPartialMessagesAreRefused(t *testing.T) {
	w := &writer{io.Discard, newRenamer("bi")}
	message := []byte("Q\x00\x00\x00\x06a\x00")
	if n, err := w.Write(message); err != nil || n != len(message) {
		t.Errorf("a whole message: %d, %v", n, err)
	}
	for length := 1; length < len(message); length++ {
		if _, err := w.Write(message[:length]); err == nil {
			t.Errorf("%d bytes are accepted", length)
		}
	}
	if _, err := w.Write([]byte("Q\x00\x00\x00\x01")); err == nil {
		t.Error("a wrong length is accepted")
	}
}
