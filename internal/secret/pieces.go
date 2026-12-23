package secret

import (
	"crypto/cipher"
	"encoding/binary"
)

// Pieces encrypts something that is too large to be in memory at once. It has a key of its
// own, made from that of the server and from what the content belongs to. So a piece can be
// read only for that, at its place, and nobody can leave out the end.
type Pieces struct {
	KeyID string
	aead  cipher.AEAD
}

// NewPieces returns what encrypts, with the current key. purpose must be unique for each
// content, such as with a random identifier.
func (k *Keyring) NewPieces(purpose string) *Pieces {
	return &Pieces{k.currentID, k.derive(k.currentID, purpose)}
}

// OpenPieces returns what decrypts, or ErrUnknownKey.
func (k *Keyring) OpenPieces(keyID, purpose string) (*Pieces, error) {
	if k.aead(keyID) == nil {
		return nil, ErrUnknownKey
	}
	return &Pieces{keyID, k.derive(keyID, purpose)}, nil
}

// Seal encrypts the piece at a position.
func (p *Pieces) Seal(position uint32, last bool, content []byte) []byte {
	return p.aead.Seal(nil, nil, content, place(position, last)) //nolint:gosec // It makes its own random nonce.
}

// Open decrypts a piece, or returns ErrDecrypt if it is not the one at this position.
func (p *Pieces) Open(position uint32, last bool, sealed []byte) ([]byte, error) {
	content, err := p.aead.Open(nil, nil, sealed, place(position, last))
	if err != nil {
		return nil, ErrDecrypt
	}
	return content, nil
}

func place(position uint32, last bool) []byte {
	encoded := binary.BigEndian.AppendUint32(nil, position)
	if last {
		return append(encoded, 1)
	}
	return append(encoded, 0)
}
