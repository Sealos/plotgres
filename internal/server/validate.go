package server

import (
	"fmt"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Invalid is the error for input that cannot be accepted. code tells programs
// what is wrong, message tells people.
func Invalid(code, message string) *APIError {
	return &APIError{Status: http.StatusUnprocessableEntity, Code: code, Message: message}
}

// CheckLine validates a text of one line, such as a name. field appears in the
// code and in the message.
func CheckLine(field, value string, least, most int) error {
	if strings.ContainsFunc(value, unicode.IsControl) {
		return Invalid("invalid_"+field, fmt.Sprintf("The %s must be one line of text.", words(field)))
	}
	return CheckText(field, value, least, most)
}

// CheckText validates a text that can have several lines.
func CheckText(field, value string, least, most int) error {
	code := "invalid_" + field
	switch n := utf8.RuneCountInString(value); {
	case n < least || n > most:
		return Invalid(code, fmt.Sprintf("The %s must have %d to %d characters.", words(field), least, most))
	case !utf8.ValidString(value): // Only from an address, because decoding JSON replaces what is wrong.
		return Invalid(code, fmt.Sprintf("The %s is not valid UTF-8.", words(field)))
	case strings.ContainsRune(value, 0): // PostgreSQL cannot store it.
		return Invalid(code, fmt.Sprintf("The %s contains a null character.", words(field)))
	}
	return nil
}

// CheckNumber validates a whole number.
func CheckNumber(field string, value, least, most int) error {
	if value < least || value > most {
		return Invalid("invalid_"+field, fmt.Sprintf("The %s must be from %d to %d.", words(field), least, most))
	}
	return nil
}

func words(field string) string { return strings.ReplaceAll(field, "_", " ") }
