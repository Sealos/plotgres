package config

import (
	"fmt"
	"io"
)

const redacted = "[redacted]"

// Secret holds a value that must not appear in logs or error messages. Every
// way of printing or encoding it gives a placeholder.
type Secret struct {
	value []byte
}

// NewSecret wraps value.
func NewSecret(value []byte) Secret { return Secret{value: value} }

// Reveal returns the protected value.
func (s Secret) Reveal() []byte { return s.value }

// Format implements fmt.Formatter, which covers every verb.
func (s Secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, redacted) }

// MarshalText covers JSON and slog.
func (s Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }
