package query

import (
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

func TestQuoteLiteral(t *testing.T) {
	for text, want := range map[string]string{"reader": "'reader'", "o'b": "'o''b'", `a\'b`: ` E'a\\''b'`} {
		if got := quoteLiteral(text); got != want {
			t.Errorf("%s: %s, want %s", text, got, want)
		}
	}
}
