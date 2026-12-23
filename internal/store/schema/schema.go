// Package schema gives the schema of the metadata database its name.
//
// All SQL of Plotgres, the migrations too, calls that schema plotgres. If it has another
// name, [Use] puts that name into each statement on its way to the server. So nobody who
// writes a query has to think of it, and with the default name nothing is changed at all.
package schema

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Default is the name in the SQL of Plotgres.
const Default = "plotgres"

// maxLength is in bytes. PostgreSQL cuts longer names.
const maxLength = 63

// Installations is a subquery for the OIDs of the schemas that hold the metadata of a
// Plotgres, whatever their names. It looks for the history of migrations and for the setup
// token, which every version has, and reads no table but the system catalogs.
//
// Others also have a table schema_migrations, so that one alone is not enough. But only
// the owner of the metadata could make it look different, and Plotgres would then not
// start. A schema with the default name needs only the history.
const Installations = `
	SELECT history.relnamespace
	FROM pg_class history
	JOIN pg_namespace owner ON owner.oid = history.relnamespace
	WHERE history.relname = 'schema_migrations' AND (
		owner.nspname = '` + Default + `'
		OR EXISTS (SELECT FROM pg_attribute a WHERE a.attrelid = history.oid AND a.attname = 'checksum')
			AND EXISTS (
				SELECT FROM pg_class settings JOIN pg_attribute a ON a.attrelid = settings.oid
				WHERE settings.relnamespace = history.relnamespace AND settings.relname = 'instance_settings'
					AND a.attname = 'setup_token_hash'))`

// Check returns an error if name cannot be the schema of Plotgres.
func Check(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("must not be empty")
	case len(name) > maxLength:
		return fmt.Errorf("must have at most %d bytes, because PostgreSQL cuts longer names", maxLength)
	case strings.HasPrefix(name, "pg_"):
		return errors.New("must not start with pg_, which PostgreSQL reserves for itself")
	case name == "information_schema", name == "public":
		return fmt.Errorf("must not be %s: Plotgres needs a schema of its own", name)
	case strings.TrimSpace(name) != name:
		return errors.New("must not start or end with a space")
	case !utf8.ValidString(name), strings.ContainsFunc(name, unicode.IsControl):
		return errors.New("must be text without control characters")
	case strings.Contains(name, "$$"):
		// It would end the block of code in the first migration.
		return errors.New("must not contain $$")
	}
	return nil
}

// LockKey is the key of the advisory lock for the migrations. Installations in one database
// have different ones. The one for the default name must never change, or two versions could
// migrate at the same time. The same is true for how the others are made.
func LockKey(name string) int64 {
	if name == Default {
		return 0x706c6f7467726573 // "plotgres"
	}
	sum := sha256.Sum256([]byte("plotgres migrations " + name))
	return int64(binary.BigEndian.Uint64(sum[:])) //nolint:gosec // Any 64 bits will do.
}
