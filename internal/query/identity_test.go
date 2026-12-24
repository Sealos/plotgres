package query

import (
	"errors"
	"fmt"
	"strings"
	"testing"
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
