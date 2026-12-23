package secret

import (
	"bytes"
	"errors"
	"testing"
)

func TestPiecesBelongToTheirPlace(t *testing.T) {
	old, current := key(1), key(2)
	k := keyring(t, old)
	p := k.NewPieces("result 1")
	first, last := p.Seal(0, false, []byte("first")), p.Seal(1, true, []byte("last"))
	if bytes.Contains(first, []byte("first")) || bytes.Equal(first, p.Seal(0, false, []byte("first"))) {
		t.Error("a piece is not encrypted, or twice in the same way")
	}
	renewed := keyring(t, current, old)
	open, err := renewed.OpenPieces(p.KeyID, "result 1")
	if err != nil {
		t.Fatal(err)
	}
	for position, want := range map[uint32]string{0: "first", 1: "last"} {
		sealed := map[uint32][]byte{0: first, 1: last}[position]
		if got, err := open.Open(position, position == 1, sealed); err != nil || string(got) != want {
			t.Errorf("piece %d = %q, %v", position, got, err)
		}
	}
	other, err := renewed.OpenPieces(p.KeyID, "result 2")
	if err != nil {
		t.Fatal(err)
	}
	for name, attempt := range map[string]func() ([]byte, error){
		"another content":  func() ([]byte, error) { return other.Open(0, false, first) },
		"another place":    func() ([]byte, error) { return open.Open(1, false, first) },
		"an earlier end":   func() ([]byte, error) { return open.Open(0, true, first) },
		"no end":           func() ([]byte, error) { return open.Open(1, false, last) },
		"a changed piece":  func() ([]byte, error) { return open.Open(0, false, append([]byte{first[0] ^ 1}, first[1:]...)) },
		"nothing":          func() ([]byte, error) { return open.Open(0, false, nil) },
		"the wrong key id": func() ([]byte, error) { return renewed.NewPieces("result 1").Open(0, false, first) },
	} {
		if got, err := attempt(); !errors.Is(err, ErrDecrypt) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	if _, err := keyring(t, current).OpenPieces(p.KeyID, "result 1"); !errors.Is(err, ErrUnknownKey) {
		t.Errorf("without the old key: %v", err)
	}
}
