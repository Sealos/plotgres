package query

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/config"
)

// SignedIdentitySetting is the PostgreSQL setting that holds the user's identity on connections with an
// IdentityKey. Policies do not read it but call plotgres_identity.email(), which checks the signature.
const SignedIdentitySetting = "plotgres.signed_user"

// IdentityKey proves to a database who runs a query, so that nobody who writes SQL can name someone else.
// Plotgres and the database share it. See docs/adr/0044. The zero value is no key.
type IdentityKey struct {
	// id tells keys apart where a Connection is printed or compared. It says nothing about the key.
	id  string
	key config.Secret
}

var identityKeyText = regexp.MustCompile(`^[0-9a-f]{64}$`)

// NewIdentityKeyText returns a new key as text, for ParseIdentityKey.
func NewIdentityKeyText() string {
	var key [32]byte
	_, _ = rand.Read(key[:]) // Never fails.
	return hex.EncodeToString(key[:])
}

// ParseIdentityKey reads a key that NewIdentityKeyText made.
func ParseIdentityKey(text string) (IdentityKey, bool) {
	if !identityKeyText.MatchString(text) {
		return IdentityKey{}, false
	}
	key, err := hex.DecodeString(text)
	if err != nil {
		return IdentityKey{}, false
	}
	return IdentityKey{id: hex.EncodeToString(mac(key, "plotgres identity key identifier"))[:16], key: config.NewSecret(key)}, true
}

// ID is different for each key and empty for none.
func (k IdentityKey) ID() string { return k.id }

func mac(key []byte, message string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(message))
	return h.Sum(nil)
}

// identityVersion begins what is signed. Another form of it needs another version.
const identityVersion = "plotgres identity 1 "

// challengeSQL names the transaction. A pooler makes up the number of the process that it tells the client, so
// the server itself has to say it. The time is a numeric, whose text no setting changes.
const challengeSQL = `pg_catalog.pg_backend_pid()::pg_catalog.text OPERATOR(pg_catalog.||) ' ' OPERATOR(pg_catalog.||)
	EXTRACT(epoch FROM pg_catalog.transaction_timestamp())::pg_catalog.text`

const signedIdentitySQL = `SELECT pg_catalog.set_config('` + SignedIdentitySetting + `', $1, true)`

// sign returns the value of SignedIdentitySetting for one transaction. The identity comes last, so that no other
// one leads to the same text.
func (k IdentityKey) sign(challenge, identity string) []byte {
	return []byte(hex.EncodeToString(mac(k.key.Reveal(), identityVersion+challenge+" "+identity)) + " " + identity)
}

// IdentitySetup is the SQL that whoever owns a database runs for a connection with this key. It can run again, also
// with a new key, which then replaces the one with the same label.
func (k IdentityKey) IdentitySetup(label string) string {
	// The two blocks of HMAC (RFC 2104), so that the database needs sha256() only.
	var inner, outer [sha256.BlockSize]byte
	copy(inner[:], k.key.Reveal())
	outer = inner
	for i := range inner {
		inner[i] ^= 0x36
		outer[i] ^= 0x5c
	}
	return strings.NewReplacer(
		"{label}", quoteLiteral(label), "{inner}", hex.EncodeToString(inner[:]), "{outer}", hex.EncodeToString(outer[:]),
		"{setting}", SignedIdentitySetting, "{version}", identityVersion, "{challenge}", challengeSQL,
	).Replace(identitySetupSQL)
}

func quoteLiteral(text string) string {
	quoted := "'" + strings.ReplaceAll(text, "'", "''") + "'"
	if strings.Contains(text, `\`) {
		quoted = " E" + strings.ReplaceAll(quoted, `\`, `\\`)
	}
	return quoted
}

// identitySetupSQL holds against people who write any SQL only because of all of this:
//   - The function runs as its owner, and nobody else can read the keys.
//   - Its body is parsed once, when it is created, and its search path is fixed. So no setting or object of the
//     person who asks changes what it means.
//   - No key is ever the value of a variable or a parameter. PostgreSQL would show those to the person who asks, in
//     the plan that it prints with debug_print_plan.
//   - PARALLEL RESTRICTED, because another process has another number.
//   - It compares hashes of the signatures, so the time that this takes says nothing about them.
const identitySetupSQL = `BEGIN;
CREATE SCHEMA IF NOT EXISTS plotgres_identity;
CREATE TABLE IF NOT EXISTS plotgres_identity.keys (
  label text PRIMARY KEY,
  inner_key bytea NOT NULL,
  outer_key bytea NOT NULL,
  added_at timestamptz NOT NULL DEFAULT now()
);
REVOKE ALL ON plotgres_identity.keys FROM PUBLIC;
INSERT INTO plotgres_identity.keys (label, inner_key, outer_key) VALUES ({label},
  decode('{inner}', 'hex'),
  decode('{outer}', 'hex'))
ON CONFLICT (label) DO UPDATE SET inner_key = excluded.inner_key, outer_key = excluded.outer_key, added_at = now();

-- The email of the person who runs a query in Plotgres, or null.
CREATE OR REPLACE FUNCTION plotgres_identity.email() RETURNS text
LANGUAGE sql STABLE SECURITY DEFINER PARALLEL RESTRICTED SET search_path = pg_catalog, pg_temp
RETURN (
  SELECT substr(signed.value, 66)
  FROM (SELECT current_setting('{setting}', true) AS value) signed
  WHERE signed.value ~ '^[0-9a-f]{64} .' AND EXISTS (
    SELECT FROM plotgres_identity.keys k
    WHERE sha256(sha256(k.outer_key || sha256(k.inner_key || convert_to('{version}' || {challenge}
        || ' ' || substr(signed.value, 66), 'UTF8'))))
      = sha256(decode(CASE WHEN signed.value ~ '^[0-9a-f]{64} ' THEN left(signed.value, 64) ELSE '' END, 'hex')))
);
GRANT USAGE ON SCHEMA plotgres_identity TO PUBLIC;
GRANT EXECUTE ON FUNCTION plotgres_identity.email() TO PUBLIC;
COMMIT;
`

// identityStateSQL looks at the setup and at every role that the session can become. Its columns are the first role
// that can read or change the keys or the function, the first that owns a table with policies, and whether the
// function is there for the session's role.
//
// An owner can turn policies off. On PostgreSQL 14 and 15 a statement can leave the read-only mode, and with
// CREATEROLE it can also join the owner there. On later versions a table that forces its policies would be safe, but a rule
// without exceptions is easier to keep.
const identityStateSQL = `, setup AS MATERIALIZED (
	SELECT p.oid, p.proowner, n.oid AS schema, n.nspowner, k.oid AS keys, k.relowner
	FROM pg_namespace n
		JOIN pg_proc p ON p.pronamespace = n.oid AND p.proname = 'email' AND p.pronargs = 0 AND p.prosecdef
		JOIN pg_class k ON k.relnamespace = n.oid AND k.relname = 'keys'
	WHERE n.nspname = 'plotgres_identity'
)
SELECT ` // The columns need firstRole.

var identitySQL = reachableRoles + identityStateSQL +
	firstRole(`EXISTS (SELECT FROM setup s WHERE has_any_column_privilege(r.oid, s.keys, 'SELECT, INSERT, UPDATE')
		OR has_table_privilege(r.oid, s.keys, 'DELETE, TRUNCATE, TRIGGER')
		OR pg_has_role(r.oid, s.proowner, 'USAGE') OR pg_has_role(r.oid, s.nspowner, 'USAGE') OR pg_has_role(r.oid, s.relowner, 'USAGE')
		OR `+createsAnyRole+`)`) + ", " +
	firstRole("EXISTS (SELECT FROM pg_class c WHERE c.relrowsecurity AND pg_has_role(r.oid, c.relowner, 'USAGE'))") + `,
	EXISTS (SELECT FROM setup s WHERE has_function_privilege(s.oid, 'EXECUTE') AND has_schema_privilege(s.schema, 'USAGE'))::text`

// checkIdentity returns a *RefusedError unless the database accepts the signatures of k and no others, and the role
// cannot get around them. It leaves the setting behind in the transaction.
func (in inspector) checkIdentity(ctx context.Context, k IdentityKey) error {
	state, err := in.row(ctx, in.withPrivilege(identitySQL), 3)
	if err != nil {
		return err
	}
	switch open, owner, installed := state[0], state[1], state[2]; {
	case open != "":
		return &RefusedError{RefusedIdentityOpen, open}
	case owner != "":
		return &RefusedError{RefusedIdentityOwner, owner}
	case installed != "true":
		return &RefusedError{Reason: RefusedIdentityMissing}
	}
	challenge, err := in.row(ctx, "SELECT "+challengeSQL, 1)
	if err != nil {
		return err
	}
	const somebody, other = "somebody@example.org", "other@example.org"
	right := k.sign(challenge[0], somebody)
	for _, try := range []struct{ value, want string }{
		{string(right), somebody},
		{strings.TrimSuffix(string(right), somebody) + other, ""},
		{string(k.sign("0 "+challenge[0], somebody)), ""},
		{somebody, ""},
	} {
		if _, err := in.row(ctx, signedIdentitySQL, 1, try.value); err != nil {
			return err
		}
		got, err := in.row(ctx, "SELECT plotgres_identity.email()", 1)
		if failed := new(pgconn.PgError); errors.As(err, &failed) {
			return &RefusedError{Reason: RefusedIdentityMissing} // Something else has this name.
		}
		if err != nil {
			return err
		}
		if got[0] != try.want {
			return &RefusedError{Reason: RefusedIdentityKey}
		}
	}
	return nil
}

// plainIdentitySQL finds a policy, and else a function, that still believes IdentitySetting. Everyone can set that.
const plainIdentitySQL = `SELECT coalesce(
	(SELECT 'policy ' || quote_ident(p.polname) || ' of ' || p.polrelid::regclass::text FROM pg_policy p
		WHERE concat(pg_get_expr(p.polqual, p.polrelid), pg_get_expr(p.polwithcheck, p.polrelid)) ~* $1 ORDER BY 1 LIMIT 1),
	(SELECT 'function ' || p.oid::regprocedure::text FROM pg_proc p JOIN pg_language l ON l.oid = p.prolang
		WHERE l.lanname NOT IN ('internal', 'c') AND concat(p.prosrc, pg_get_function_sqlbody(p.oid)) ~* $1 ORDER BY 1 LIMIT 1))`

func (in inspector) plainIdentity(ctx context.Context) ([]Warning, error) {
	found, err := in.row(ctx, plainIdentitySQL, 1, `plotgres\."?user\M`)
	if err != nil || found[0] == "" {
		return nil, err
	}
	return []Warning{{WarnPlainIdentity, found[0]}}, nil
}

// withPrivilege completes a statement that begins with reachableRoles.
func (in inspector) withPrivilege(sql string) string {
	privilege := "MEMBER"
	if in.version >= 160000 {
		privilege = "SET"
	}
	return fmt.Sprintf(sql, privilege)
}
