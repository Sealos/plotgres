package query

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/pgdial"
)

func TestIdentityKeyText(t *testing.T) {
	text := NewIdentityKeyText()
	key, ok := ParseIdentityKey(text)
	if !ok || key.ID() == "" {
		t.Fatalf("%q is refused", text)
	}
	for _, wrong := range []string{"", text[1:], text + "0", strings.ToUpper(text[:63]) + "G", text + "\n"} {
		if _, ok := ParseIdentityKey(wrong); ok {
			t.Errorf("%q is accepted", wrong)
		}
	}
	connection := Connection{IdentityKey: key}
	for _, printed := range []string{fmt.Sprintf("%#v %+v %v", connection, connection, connection), key.ID()} {
		if strings.Contains(printed, text) || strings.Contains(text, key.ID()) {
			t.Errorf("printing shows the key: %s", printed)
		}
	}
	other, _ := ParseIdentityKey(NewIdentityKeyText())
	if other.ID() == key.ID() || fmt.Sprintf("%#v", other) == fmt.Sprintf("%#v", key) {
		t.Error("two keys look the same")
	}
}

// The keys of what is shared between requests are made of it.
func TestFingerprintOfAConnection(t *testing.T) {
	text := NewIdentityKeyText()
	loaded := func(text string) Connection {
		key, ok := ParseIdentityKey(text)
		if !ok {
			t.Fatal("the key is refused")
		}
		return Connection{ID: "c", Target: pgdial.Target{Host: "db", Password: config.NewSecret([]byte("hunter2"))}, ExposeUserIdentity: true, IdentityKey: key}
	}
	first := loaded(text).Fingerprint()
	if first != loaded(text).Fingerprint() {
		t.Error("the same connection differs when it is loaded again")
	}
	password, limit, unsigned := loaded(text), loaded(text), loaded(text)
	password.Target.Password, limit.RowLimit, unsigned.IdentityKey = config.NewSecret([]byte("other")), 1, IdentityKey{}
	for name, other := range map[string]Connection{"another key": loaded(NewIdentityKeyText()), "no key": unsigned, "another password": password, "another limit": limit} {
		if other.Fingerprint() == first {
			t.Errorf("%s has the same fingerprint", name)
		}
	}
	if strings.Contains(first, "hunter2") || strings.Contains(first, text) {
		t.Error("it has a secret")
	}

	// A field that holds a secret, or anything else with an address, has to be left out of what is printed, and named
	// in Fingerprint in another way. This finds the next one.
	var look func(kind reflect.Type, path string)
	look = func(kind reflect.Type, path string) {
		if kind.Kind() == reflect.Struct {
			for i := range kind.NumField() {
				look(kind.Field(i).Type, path+"."+kind.Field(i).Name)
			}
		} else if kind.Kind() != reflect.String && kind.Kind() > reflect.Complex128 {
			t.Errorf("%s is a %s, which may not print the same each time: see Connection.Fingerprint", path, kind.Kind())
		}
	}
	for _, field := range reflect.VisibleFields(reflect.TypeFor[Connection]()) {
		if field.Name != "Target" && field.Name != "IdentityKey" { // These two are in it by their own names.
			look(field.Type, "Connection."+field.Name)
		}
	}
}

// The deadline of the setup passes in one of its two round trips. Neither may look like a success or a fault of the SQL.
func TestSlowSignedSetupIsATimeout(t *testing.T) {
	t.Parallel()
	key, _ := ParseIdentityKey(NewIdentityKeyText())
	for name, connection := range map[string]Connection{
		"settings, stopped":   lateServer(t, "'statement_timeout'", obeyed),
		"settings, finished":  lateServer(t, "'statement_timeout'"),
		"signature, stopped":  lateServer(t, SignedIdentitySetting, obeyed),
		"signature, finished": lateServer(t, SignedIdentitySetting),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := hostileManager(t)
			c, err := m.pools.get(t.Context(), connection, false) // This server cannot check a signature.
			if err != nil {
				t.Fatal(err)
			}
			defer m.pools.put(c, false)
			connection.ExposeUserIdentity, connection.IdentityKey = true, key
			_, _, err = c.begin(t.Context(), Request{ID: "1", SQL: "SELECT 1", UserIdentity: "alice", Connection: connection})
			if !errors.As(err, new(*setupError)) {
				t.Errorf("error = %v", err)
			}
		})
	}
}
