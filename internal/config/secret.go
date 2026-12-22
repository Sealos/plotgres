package config

import (
	"fmt"
	"io"
)

const redacted = "[redacted]"

// Secret holds a value that must not appear in logs or error messages. Every
// way of printing or encoding it gives a placeholder.
type Secret struct {
	// A function, because fmt prints the content of unexported fields without
	// calling Format, and functions have no content to print.
	reveal func() []byte
}

// NewSecret wraps value.
func NewSecret(value []byte) Secret {
	return Secret{func() []byte { return value }}
}

// Reveal returns the protected value, or nil if there is none.
func (s Secret) Reveal() []byte {
	if s.reveal == nil {
		return nil
	}
	return s.reveal()
}

// Format implements fmt.Formatter, which covers every verb.
func (s Secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, redacted) }

// MarshalText covers JSON and slog.
func (s Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }
