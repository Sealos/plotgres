package secret

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/config"
)

var binding = Binding{
	ConnectionID:  "0b6cf6a2-0f0c-4c55-9d3b-0d8a1f2f7a11",
	Host:          "db.example.com",
	Port:          5432,
	Username:      "reader",
	TLSMode:       "verify-full",
	CACertificate: "certificate",
}

func key(b byte) config.Secret { return config.NewSecret(bytes.Repeat([]byte{b}, 32)) }

func keyring(t *testing.T, current config.Secret, previous ...config.Secret) *Keyring {
	t.Helper()
	k, err := NewKeyring(current, previous...)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestRoundTrip(t *testing.T) {
	k := keyring(t, key(1))
	for _, password := range []string{"hunter2", "", "pässwörd \x00", strings.Repeat("x", 10_000)} {
		encrypted := k.Encrypt(config.NewSecret([]byte(password)), binding)
		if password != "" && bytes.Contains(encrypted.Ciphertext, []byte(password)) {
			t.Error("the ciphertext contains the password")
		}
		got, err := k.Decrypt(encrypted, binding)
		if err != nil || string(got.Reveal()) != password {
			t.Errorf("Decrypt = %q, %v, want %q", got.Reveal(), err, password)
		}
	}
}

func TestNoncesAreNotRepeated(t *testing.T) {
	k := keyring(t, key(1))
	password := config.NewSecret([]byte("hunter2"))
	if bytes.Equal(k.Encrypt(password, binding).Ciphertext, k.Encrypt(password, binding).Ciphertext) {
		t.Error("encrypting twice gives the same ciphertext")
	}
}

// Changing any single field must prevent decryption. Reflection makes a field
// that is added later, but not encoded, fail this test.
func TestPasswordIsBoundToEveryField(t *testing.T) {
	k := keyring(t, key(1))
	encrypted := k.Encrypt(config.NewSecret([]byte("hunter2")), binding)
	for i := range reflect.TypeFor[Binding]().NumField() {
		changed := binding
		field := reflect.ValueOf(&changed).Elem().Field(i)
		if field.Kind() == reflect.String {
			field.SetString(field.String() + "x")
		} else if field.CanUint() {
			field.SetUint(field.Uint() + 1)
		} else {
			t.Fatalf("no test for a field of kind %s", field.Kind())
		}
		if _, err := k.Decrypt(encrypted, changed); !errors.Is(err, ErrDecrypt) {
			t.Errorf("changed %s: error = %v", reflect.TypeFor[Binding]().Field(i).Name, err)
		}
	}
}

func TestBindingIsUnambiguous(t *testing.T) {
	k := keyring(t, key(1))
	encrypted := k.Encrypt(config.NewSecret([]byte("hunter2")), Binding{Host: "db.example.com", Username: "reader"})
	for _, shifted := range []Binding{
		{Host: "db.example.comreader"},
		{Host: "db.example.co", Username: "mreader"},
		{ConnectionID: "db.example.com", Host: "reader"},
	} {
		if _, err := k.Decrypt(encrypted, shifted); !errors.Is(err, ErrDecrypt) {
			t.Errorf("%+v: error = %v", shifted, err)
		}
	}
}

func TestTamperedCiphertext(t *testing.T) {
	k := keyring(t, key(1))
	encrypted := k.Encrypt(config.NewSecret([]byte("hunter2")), binding)
	for i := range encrypted.Ciphertext {
		changed := Encrypted{encrypted.KeyID, bytes.Clone(encrypted.Ciphertext)}
		changed.Ciphertext[i] ^= 1
		if _, err := k.Decrypt(changed, binding); !errors.Is(err, ErrDecrypt) {
			t.Fatalf("byte %d changed: error = %v", i, err)
		}
	}
	for _, size := range []int{0, 5, 12, 27} {
		if _, err := k.Decrypt(Encrypted{encrypted.KeyID, encrypted.Ciphertext[:size]}, binding); !errors.Is(err, ErrDecrypt) {
			t.Errorf("cut to %d bytes: error = %v", size, err)
		}
	}
}

func TestRotation(t *testing.T) {
	encrypted := keyring(t, key(1)).Encrypt(config.NewSecret([]byte("hunter2")), binding)

	rotated := keyring(t, key(2), key(3), key(1))
	if got, err := rotated.Decrypt(encrypted, binding); err != nil || string(got.Reveal()) != "hunter2" {
		t.Errorf("Decrypt with a previous key = %q, %v", got.Reveal(), err)
	}
	if !rotated.Outdated(encrypted) {
		t.Error("a password under a previous key is not outdated")
	}
	if rotated.Outdated(rotated.Encrypt(config.NewSecret([]byte("hunter2")), binding)) {
		t.Error("a new password is outdated")
	}

	if _, err := keyring(t, key(2)).Decrypt(encrypted, binding); !errors.Is(err, ErrUnknownKey) {
		t.Errorf("error without the previous key = %v", err)
	}
	// The key identifier is not secret, so an attacker can change it too.
	encrypted.KeyID = rotated.currentID
	if _, err := rotated.Decrypt(encrypted, binding); !errors.Is(err, ErrDecrypt) {
		t.Errorf("error with another key's identifier = %v", err)
	}
}

func TestKeySize(t *testing.T) {
	short := config.NewSecret(make([]byte, 16))
	if _, err := NewKeyring(short); err == nil {
		t.Error("a short current key is accepted")
	}
	if _, err := NewKeyring(key(1), short); err == nil {
		t.Error("a short previous key is accepted")
	}
	if _, err := NewKeyring(config.Secret{}); err == nil {
		t.Error("a missing key is accepted")
	}
}

func TestNothingPrintsSecrets(t *testing.T) {
	secretKey := bytes.Repeat([]byte("k3y!"), 8)
	k := keyring(t, config.NewSecret(secretKey))
	encrypted := k.Encrypt(config.NewSecret([]byte("hunter2")), binding)
	password, err := k.Decrypt(encrypted, binding)
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	hidden := struct {
		k Keyring
		p config.Secret
	}{*k, password}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%x", "%d"} {
		for _, value := range []any{k, *k, hidden, password, encrypted} {
			fmt.Fprintf(&out, verb+"\n", value)
		}
	}
	encoded, err := json.Marshal([]any{k, password, encrypted})
	if err != nil {
		t.Fatal(err)
	}
	out.Write(encoded)
	slog.New(slog.NewJSONHandler(&out, nil)).Info("x", "k", k, "p", password)
	slog.New(slog.NewTextHandler(&out, nil)).Info("x", "k", k, "p", password, "h", hidden)

	for _, secret := range [][]byte{secretKey[:8], []byte("hunter2")} {
		decimal := strings.Trim(fmt.Sprintf("%d", secret[:4]), "[]")
		for _, form := range []string{string(secret), hex.EncodeToString(secret), decimal, base64.StdEncoding.EncodeToString(secret)[:8]} {
			if strings.Contains(out.String(), form) {
				t.Errorf("output contains %q", form)
			}
		}
	}
	// The first words of an AES key schedule are the key itself, as numbers.
	if strings.Contains(out.String(), fmt.Sprint(uint32('k')<<24|uint32('3')<<16|uint32('y')<<8|uint32('!'))) {
		t.Error("output contains the key schedule")
	}
}

func TestSealedValues(t *testing.T) {
	old := keyring(t, key(1))
	sealed := old.Seal("cookie", []byte("hunter2"))
	if bytes.Contains(sealed, []byte("hunter2")) {
		t.Error("the value can be read")
	}
	if opened, ok := keyring(t, key(2), key(1)).Open("cookie", sealed); !ok || string(opened) != "hunter2" {
		t.Errorf("after the key was replaced: %q, %v", opened, ok)
	}
	if _, ok := old.Open("other", sealed); ok {
		t.Error("it opens for another purpose")
	}
	if _, ok := keyring(t, key(2)).Open("cookie", sealed); ok {
		t.Error("it opens with another key")
	}
	for i := range sealed {
		changed := bytes.Clone(sealed)
		changed[i] ^= 1
		if _, ok := old.Open("cookie", changed); ok {
			t.Errorf("it opens although byte %d changed", i)
		}
		if _, ok := old.Open("cookie", sealed[:i]); ok {
			t.Errorf("it opens with only %d bytes", i)
		}
	}
}
