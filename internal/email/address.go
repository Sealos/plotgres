package email

import (
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxAddressLength = 254

// ParseAddress returns an address that a person entered in the form in which it is stored, or
// false if messages cannot be sent there. A name beside the address is not accepted.
func ParseAddress(text string) (string, bool) {
	address := strings.ToLower(strings.TrimSpace(text))
	parsed, err := mail.ParseAddress(address)
	return address, err == nil && parsed.Address == address && utf8.RuneCountInString(address) <= maxAddressLength &&
		strings.Count(address, "@") == 1 && !strings.ContainsFunc(address, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}
