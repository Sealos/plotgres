// Package secret encrypts the passwords of connections for storage in the
// metadata database.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/Sealos/plotgres/internal/config"
)

const keySize = 32

var (
	// ErrUnknownKey means that the key which encrypted a password is neither the
	// current one nor one of the previous ones.
	ErrUnknownKey = errors.New("the password was encrypted with a key that is not configured")
	// ErrDecrypt means that the ciphertext or its binding changed.
	ErrDecrypt = errors.New("the password cannot be decrypted for this connection")
)

// Binding lists the settings that decide where a password is sent. Decryption
// succeeds only with the same values that were used for encryption, so someone
// who can write to the metadata database cannot redirect a password.
type Binding struct {
	ConnectionID  string
	Host          string
	Port          uint16
	Username      string
	TLSMode       string
	CACertificate string
}

// Encrypted is a password as it is stored.
type Encrypted struct {
	KeyID      string
	Ciphertext []byte
}

// Keyring encrypts with the current key, and decrypts with it or a previous one.
type Keyring struct {
	currentID string
	// A function, because fmt would print the key schedule inside an AEAD that is
	// held in a field.
	aead func(keyID string) cipher.AEAD
}

// NewKeyring returns a keyring. Each key must have 32 bytes.
func NewKeyring(current config.Secret, previous ...config.Secret) (*Keyring, error) {
	aeads := make(map[string]cipher.AEAD, 1+len(previous))
	for _, key := range append([]config.Secret{current}, previous...) {
		if len(key.Reveal()) != keySize {
			return nil, fmt.Errorf("an encryption key must have %d bytes", keySize)
		}
		block, err := aes.NewCipher(key.Reveal())
		if err != nil {
			return nil, fmt.Errorf("create the cipher: %w", err)
		}
		aead, err := cipher.NewGCMWithRandomNonce(block)
		if err != nil {
			return nil, fmt.Errorf("create the cipher: %w", err)
		}
		aeads[keyID(key)] = aead
	}
	return &Keyring{
		currentID: keyID(current),
		aead:      func(id string) cipher.AEAD { return aeads[id] },
	}, nil
}

// keyID derives a name that reveals nothing about the key, so operators do not
// have to invent and keep track of one.
func keyID(key config.Secret) string {
	mac := hmac.New(sha256.New, key.Reveal())
	mac.Write([]byte("plotgres key identifier"))
	return hex.EncodeToString(mac.Sum(nil)[:8])
}

// Encrypt encrypts a password with the current key.
func (k *Keyring) Encrypt(password config.Secret, binding Binding) Encrypted {
	ciphertext := k.aead(k.currentID).Seal(nil, nil, password.Reveal(), binding.encode()) //nolint:gosec // It makes its own random nonce.
	return Encrypted{KeyID: k.currentID, Ciphertext: ciphertext}
}

// Decrypt returns the password, ErrUnknownKey or ErrDecrypt.
func (k *Keyring) Decrypt(encrypted Encrypted, binding Binding) (config.Secret, error) {
	aead := k.aead(encrypted.KeyID)
	if aead == nil {
		return config.Secret{}, ErrUnknownKey
	}
	password, err := aead.Open(nil, nil, encrypted.Ciphertext, binding.encode())
	if err != nil {
		return config.Secret{}, ErrDecrypt
	}
	return config.NewSecret(password), nil
}

// Seal protects a value that someone else keeps for the server, such as a cookie:
// they can neither read nor change it. Open needs the same purpose.
func (k *Keyring) Seal(purpose string, value []byte) []byte {
	return k.aead(k.currentID).Seal([]byte(k.currentID), nil, value, sealed(purpose)) //nolint:gosec // It makes its own random nonce.
}

// Open returns a value that Seal protected with the current key or a previous one.
func (k *Keyring) Open(purpose string, value []byte) ([]byte, bool) {
	if len(value) < len(k.currentID) {
		return nil, false
	}
	aead := k.aead(string(value[:len(k.currentID)]))
	if aead == nil {
		return nil, false
	}
	opened, err := aead.Open(nil, nil, value[len(k.currentID):], sealed(purpose))
	return opened, err == nil
}

// sealed never equals an encoded Binding.
func sealed(purpose string) []byte { return []byte("plotgres sealed value 1\x00" + purpose) }

// Outdated reports whether a password should be encrypted again, because it uses
// a previous key.
func (k *Keyring) Outdated(encrypted Encrypted) bool { return encrypted.KeyID != k.currentID }

// encode prefixes each field with its length, so that no two bindings have the
// same encoding. Changing it makes every stored password unreadable.
func (b Binding) encode() []byte {
	encoded := []byte("plotgres connection password 1\x00")
	encoded = binary.BigEndian.AppendUint16(encoded, b.Port)
	for _, field := range []string{b.ConnectionID, b.Host, b.Username, b.TLSMode, b.CACertificate} {
		encoded = binary.BigEndian.AppendUint64(encoded, uint64(len(field)))
		encoded = append(encoded, field...)
	}
	return encoded
}
