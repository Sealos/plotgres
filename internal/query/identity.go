package query

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/pgdial"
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

// signatureRejected is the SQLSTATE with which plotgres_identity.email() refuses a signature. It is not one of PostgreSQL.
const signatureRejected = "PLT01"

// refusedSignature returns a *RefusedError if err comes from a statement in which the database did not accept the
// signature, and nil for others. The key can go after acceptedIdentitySQL asked for it.
func refusedSignature(err error) *RefusedError {
	state := ""
	if known, server := new(SQLError), new(pgconn.PgError); errors.As(err, &known) {
		state = known.SQLState
	} else if errors.As(err, &server) {
		state = server.Code
	}
	if state != signatureRejected {
		return nil
	}
	return &RefusedError{Reason: RefusedIdentityKey}
}

// acceptedIdentitySQL asks the function of the policies whom it takes the person for.
const acceptedIdentitySQL = "SELECT plotgres_identity.email()"

// accepted returns a *RefusedError unless the answer to acceptedIdentitySQL is identity. Without that, a query would
// succeed with the rows that are left when the policies know nobody.
func accepted(reader *pgconn.ResultReader, identity string) error {
	known := false
	for first := true; reader.NextRow(); first = false {
		values := reader.Values()
		known = first && len(values) == 1 && string(values[0]) == identity
	}
	if _, err := reader.Close(); err != nil {
		return refusedFunction(err)
	}
	if !known {
		return &RefusedError{Reason: RefusedIdentityKey}
	}
	return nil
}

// refusedFunction is for an error of the function: it is not there any more, or something else has its name.
func refusedFunction(err error) error {
	if refused := refusedSignature(err); refused != nil {
		return refused
	}
	if failed := new(pgconn.PgError); errors.As(err, &failed) && failed.Code != queryCanceled && !pgdial.Fatal(failed) {
		return &RefusedError{Reason: RefusedIdentityMissing}
	}
	return err
}

// sign returns the value of SignedIdentitySetting for one transaction. The identity comes last, so that no other
// one leads to the same text.
func (k IdentityKey) sign(challenge, identity string) []byte {
	return []byte(hex.EncodeToString(mac(k.key.Reveal(), identityVersion+challenge+" "+identity)) + " " + identity)
}

// IdentityKeyID is what IdentityKey.ID returns.
var IdentityKeyID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// IdentitySetup is the SQL that whoever owns a database runs for a connection with this key. It takes the keys with the
// IDs in replaces away, which must match IdentityKeyID, and leaves those of other connections.
func (k IdentityKey) IdentitySetup(replaces ...string) string {
	remove := ""
	for _, id := range replaces {
		remove += "DELETE FROM plotgres_identity.keys WHERE id = '" + id + "';\n"
	}
	// The two blocks of HMAC (RFC 2104), so that the database needs sha256() only.
	var inner, outer [sha256.BlockSize]byte
	copy(inner[:], k.key.Reveal())
	outer = inner
	for i := range inner {
		inner[i] ^= 0x36
		outer[i] ^= 0x5c
	}
	return strings.NewReplacer(
		"{id}", k.id, "{remove}", remove, "{inner}", hex.EncodeToString(inner[:]), "{outer}", hex.EncodeToString(outer[:]),
		"{setting}", SignedIdentitySetting, "{version}", identityVersion, "{rejected}", signatureRejected, "{challenge}", challengeSQL,
	).Replace(identitySetupSQL)
}

// identitySetupSQL holds against people who write any SQL only because of all of this:
//   - The function runs as its owner, and nobody else can read the keys.
//   - Its body is parsed once, when it is created, and in this transaction only the functions of PostgreSQL are in the
//     search path. So nothing that others made before means something here, and no setting changes it later.
//   - No key is ever the value of a variable or a parameter. PostgreSQL would show those to the person who asks, in
//     the plan that it prints with debug_print_plan.
//   - PARALLEL RESTRICTED, because another process has another number.
//   - A signature that is not right is an error and not null. The error comes from the statement that needs the name, so
//     it sees the same keys as the rows. Null would leave the rows that anyone may see, in a total that looks right.
//     Without a signature there is no error: others use the database too.
//   - It compares hashes of the signatures, so the time that this takes says nothing about them.
const identitySetupSQL = `BEGIN;
SET LOCAL search_path = pg_catalog, pg_temp;
CREATE SCHEMA IF NOT EXISTS plotgres_identity;
CREATE TABLE IF NOT EXISTS plotgres_identity.keys (
  id text PRIMARY KEY,
  inner_key bytea NOT NULL,
  outer_key bytea NOT NULL,
  added_at timestamptz NOT NULL DEFAULT now()
);
REVOKE ALL ON plotgres_identity.keys FROM PUBLIC;
{remove}INSERT INTO plotgres_identity.keys (id, inner_key, outer_key) VALUES ('{id}',
  decode('{inner}', 'hex'),
  decode('{outer}', 'hex'))
ON CONFLICT (id) DO NOTHING;

CREATE OR REPLACE FUNCTION plotgres_identity.reject() RETURNS text
LANGUAGE plpgsql PARALLEL RESTRICTED SET search_path = pg_catalog, pg_temp
AS $$ BEGIN RAISE EXCEPTION 'plotgres_identity does not accept this signature' USING ERRCODE = '{rejected}'; END $$;

-- The email of the person who runs a query in Plotgres. It is null for everyone who uses the database in another way.
CREATE OR REPLACE FUNCTION plotgres_identity.email() RETURNS text
LANGUAGE sql STABLE SECURITY DEFINER PARALLEL RESTRICTED SET search_path = pg_catalog, pg_temp
RETURN (
  SELECT CASE WHEN coalesce(signed.value, '') = '' THEN NULL
  WHEN signed.value ~ '^[0-9a-f]{64} .' AND EXISTS (
    SELECT FROM plotgres_identity.keys k
    WHERE sha256(sha256(k.outer_key || sha256(k.inner_key || convert_to('{version}' || {challenge}
        || ' ' || substr(signed.value, 66), 'UTF8'))))
      = sha256(decode(CASE WHEN signed.value ~ '^[0-9a-f]{64} ' THEN left(signed.value, 64) ELSE '' END, 'hex')))
  THEN substr(signed.value, 66)
  ELSE plotgres_identity.reject() END
  FROM (SELECT current_setting('{setting}', true) AS value) signed
);

-- The names of the keys, so that Plotgres can show those that nobody uses. They say nothing about the keys.
CREATE OR REPLACE FUNCTION plotgres_identity.key_ids() RETURNS text[]
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp
RETURN (SELECT array_agg(k.id ORDER BY k.added_at, k.id) FROM plotgres_identity.keys k);
GRANT USAGE ON SCHEMA plotgres_identity TO PUBLIC;
GRANT EXECUTE ON FUNCTION plotgres_identity.reject(), plotgres_identity.email(), plotgres_identity.key_ids() TO PUBLIC;
COMMIT;
`

// identityRoles are the session's role and every role that it belongs to in any way, also only to give it to others. Whoever
// knows the password of the role can sign in without Plotgres, and give themselves the rest. The name reachable is that
// of reachableRoles, for the conditions that both use.
const identityRoles = `
WITH session AS (
	SELECT oid FROM pg_roles WHERE rolname = session_user
), reachable AS MATERIALIZED (
	SELECT r.oid, r.rolname, r.rolsuper, r.rolbypassrls, r.rolreplication, r.rolcreaterole, r.oid <> session.oid AS other
	FROM pg_roles r, session WHERE pg_has_role(session.oid, r.oid, 'MEMBER')
)`

// importsFiles is for a role that can copy a file of the server into the database, and read it there.
const importsFiles = `EXISTS (SELECT FROM pg_proc p WHERE p.pronamespace = 'pg_catalog'::regnamespace AND p.proname = 'lo_import'
	AND has_function_privilege(r.oid, p.oid, 'EXECUTE'))`

// identityStateSQL looks at the setup and the roles. Its columns are the first role that can get at the keys or change
// the function, the first that owns a table with policies, and whether the function is there for the session's role.
//
// The keys are open to whoever reads or writes files of the server or runs programs there, and the SQL of the setup
// has them, so whoever sees the statements of others could find them. An owner can turn policies off. A table that forces
// its policies would be safe in the read-only mode of PostgreSQL 16 and later, but a rule without exceptions is easier to keep.
var identityStateSQL = identityRoles + `, setup AS MATERIALIZED (
	SELECT p.oid, p.proowner, n.oid AS schema, n.nspowner, k.oid AS keys, k.relowner
	FROM pg_namespace n
		JOIN pg_proc p ON p.pronamespace = n.oid AND p.proname = 'email' AND p.pronargs = 0 AND p.prosecdef
		JOIN pg_class k ON k.relnamespace = n.oid AND k.relname = 'keys'
	WHERE n.nspname = 'plotgres_identity'
)
SELECT ` + firstRole(`r.rolsuper OR r.rolbypassrls OR r.rolreplication OR `+runsPrograms+` OR `+readsFiles+` OR `+writesFiles+`
		OR `+importsFiles+` OR `+memberOf("pg_read_all_stats")+` OR EXISTS (SELECT FROM setup s WHERE r.oid IN (s.proowner, s.nspowner, s.relowner)
			OR has_any_column_privilege(r.oid, s.keys, 'SELECT, INSERT, UPDATE') OR has_table_privilege(r.oid, s.keys, 'DELETE, TRUNCATE, TRIGGER'))`) + ", " +
	firstRole("r.oid IN (SELECT c.relowner FROM pg_class c WHERE c.relrowsecurity)") + `,
	EXISTS (SELECT FROM setup s JOIN pg_proc p ON p.pronamespace = s.schema AND p.proname = 'key_ids' AND p.pronargs = 0
		WHERE has_function_privilege(s.oid, 'EXECUTE') AND has_function_privilege(p.oid, 'EXECUTE') AND has_schema_privilege(s.schema, 'USAGE'))::text`

// plainIdentitySQL finds something in the database that reads IdentitySetting, or SignedIdentitySetting without its
// signature: a policy, a view or a function. The only one that may is that of the setup. Everyone who writes SQL can change both, so nobody would be kept from the rows of others. It does not ask who uses what,
// because a view can lead to the policies of other people, and nothing records what a function calls. A name that is put together
// while it runs cannot be found. Temporary objects of other sessions do not count: nobody else can use them, and whoever may
// make some could keep the connection from working.
//
// $1 finds the name in a tree of PostgreSQL, where a constant is a list of bytes, and $2 in text. The trees are not
// turned into SQL, which would lock the tables in them.
const plainIdentitySQL = `SELECT coalesce(
	(SELECT 'policy ' || quote_ident(p.polname) || ' of ' || p.polrelid::regclass::text FROM pg_policy p
		WHERE (p.polqual::text ~ $1 OR p.polwithcheck::text ~ $1)
			AND NOT EXISTS (SELECT FROM pg_class c WHERE c.oid = p.polrelid AND pg_is_other_temp_schema(c.relnamespace)) ORDER BY 1 LIMIT 1),
	(SELECT 'view ' || w.ev_class::regclass::text FROM pg_rewrite w JOIN pg_class c ON c.oid = w.ev_class
		WHERE c.oid >= 16384 AND NOT pg_is_other_temp_schema(c.relnamespace) AND w.ev_action::text ~ $1 ORDER BY 1 LIMIT 1),
	(SELECT 'function ' || p.oid::regprocedure::text FROM pg_proc p
		WHERE p.oid >= 16384 AND NOT pg_is_other_temp_schema(p.pronamespace)
			AND NOT (p.proname = 'email' AND p.pronargs = 0 AND p.pronamespace = (SELECT oid FROM pg_namespace WHERE nspname = 'plotgres_identity'))
			AND (p.prosqlbody::text ~ $1 OR p.proargdefaults::text ~ $1 OR p.prosrc ~* $2) ORDER BY 1 LIMIT 1))`

const plainInText = `\mplotgres\."?(signed_)?user\M`

// plainInTree is one of the two settings as the bytes of a constant, in any case, as PostgreSQL ignores that. A constant
// begins with the four bytes of its length.
var plainInTree = ` \[ \d+ \d+ \d+ \d+ (` + inTree(IdentitySetting) + "|" + inTree(SignedIdentitySetting) + `)\]`

func inTree(name string) string {
	pattern := ""
	for _, letter := range []byte(name) {
		pattern += fmt.Sprintf("(%d|%d) ", letter, bytes.ToUpper([]byte{letter})[0])
	}
	return pattern
}

// checkIdentity returns a *RefusedError unless the database accepts the signatures of k and no others, and the role
// cannot get around them.
func (in inspector) checkIdentity(ctx context.Context, k IdentityKey) error {
	state, err := in.row(ctx, identityStateSQL, 3)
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
	if err := in.try(ctx, string(right), somebody); err != nil {
		return err
	}
	for _, wrong := range []string{
		strings.TrimSuffix(string(right), somebody) + other,
		string(k.sign("0 "+challenge[0], somebody)),
		somebody,
	} {
		// The error would otherwise end the transaction.
		if err := in.pg.Exec(ctx, "SAVEPOINT plotgres_identity").Close(); err != nil {
			return err
		}
		err := in.try(ctx, wrong, "")
		if refused := new(RefusedError); !errors.As(err, &refused) {
			return cmp.Or(err, error(&RefusedError{Reason: RefusedIdentityKey}))
		} else if refused.Reason != RefusedIdentityKey {
			return err
		}
		if err := in.pg.Exec(ctx, "ROLLBACK TO SAVEPOINT plotgres_identity; RELEASE SAVEPOINT plotgres_identity").Close(); err != nil {
			return err
		}
	}
	plain, err := in.row(ctx, plainIdentitySQL, 1, plainInTree, plainInText)
	if err != nil {
		return err
	}
	if plain[0] != "" {
		return &RefusedError{RefusedIdentityPlain, plain[0]}
	}
	return nil
}

// try sets a value and returns a *RefusedError unless the function answers with want, which is never null.
func (in inspector) try(ctx context.Context, value, want string) error {
	if _, err := in.row(ctx, signedIdentitySQL, 1, value); err != nil {
		return err
	}
	return accepted(in.pg.ExecParams(ctx, acceptedIdentitySQL, nil, nil, nil, nil), want)
}

// identityKeys returns the IDs of the keys in the database. What is no ID is not from Plotgres and left out.
func (in inspector) identityKeys(ctx context.Context) ([]string, error) {
	found, err := in.row(ctx, "SELECT array_to_string(plotgres_identity.key_ids(), ' ')", 1)
	if err != nil {
		return nil, refusedFunction(err)
	}
	return slices.DeleteFunc(strings.Fields(found[0]), func(id string) bool { return !IdentityKeyID.MatchString(id) }), nil
}
