package sharing

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/Sealos/plotgres/internal/access"
)

// The token of an embed. docs/adr/0040 has the rules, and docs/embedding.md tells them to whoever makes one.
const (
	// maxEmbedToken is in characters. docs/embedding.md names it.
	maxEmbedToken = 8 << 10
	// maxEmbedLife is how long a token can live.
	maxEmbedLife = 10 * time.Minute
	// clockSkew is how far the clock of the other site can be ahead.
	clockSkew = time.Minute
)

// signingAlgorithm is the only one. What a token says about it is compared with this, and chooses nothing.
const signingAlgorithm = jose.HS256

// errTokenEnded is for a token that was good until a moment ago. It is the only thing that a visitor learns.
var errTokenEnded = errors.New("the token has ended")

// embedClaims is what a token says.
type embedClaims struct {
	Embed   string                 `json:"embed"`
	Filters map[string]signedValue `json:"filters"`
	Issued  *float64               `json:"iat"`
	Expires *float64               `json:"exp"`

	NotBefore *float64 `json:"nbf"`
	// These have no meaning here.
	Issuer  any `json:"iss"`
	Subject any `json:"sub"`
	ID      any `json:"jti"`
}

// signedValue is one text or several. None of them is empty, because an empty filter shows everything.
type signedValue []string

var errEmptyValue = errors.New("a signed filter needs a value: an empty one would show everything")

// UnmarshalJSON implements json.Unmarshaler.
func (v *signedValue) UnmarshalJSON(encoded []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber() // So that a large number stays as it is.
	var value any
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	several, isList := value.([]any)
	if !isList {
		several = []any{value}
	}
	*v = nil
	for _, one := range several {
		var text string
		switch one := one.(type) {
		case string:
			text = one
		case json.Number:
			text = one.String()
		case bool:
			text = fmt.Sprint(one)
		case nil:
			return errEmptyValue
		default:
			return errors.New("the value of a filter is a text, a number, true, false or a list of these")
		}
		if text == "" {
			return errEmptyValue
		}
		*v = append(*v, text)
	}
	if len(*v) == 0 {
		return errEmptyValue
	}
	return nil
}

// openedToken is a token whose signature was not checked yet.
type openedToken struct {
	signature *jose.JSONWebSignature
	keyID     string
}

// openToken reads only which key a token names. The errors of this file are for the log.
func openToken(token string) (openedToken, error) {
	if token == "" {
		return openedToken{}, errors.New("there is no token")
	}
	if len(token) > maxEmbedToken {
		return openedToken{}, fmt.Errorf("it has %d characters, and at most %d are accepted", len(token), maxEmbedToken)
	}
	signature, err := jose.ParseSignedCompact(token, []jose.SignatureAlgorithm{signingAlgorithm})
	if err != nil {
		return openedToken{}, fmt.Errorf("it is no token that is signed with %s", signingAlgorithm)
	}
	id, err := access.ParseID(signature.Signatures[0].Header.KeyID)
	if err != nil {
		return openedToken{}, errors.New("the header has no kid with the identifier of a key")
	}
	return openedToken{signature, id}, nil
}

// verify returns what the token says if this key signed it and it is good now.
func (t openedToken) verify(key []byte, now time.Time) (embedClaims, error) {
	var claims embedClaims
	content, err := t.signature.Verify(key)
	if err != nil {
		return claims, errors.New("the signature does not fit the key")
	}
	// It also refuses a name that is there twice, at every level, names in another case, and what comes after the claims.
	if err := jsonv2.Unmarshal(content, &claims, jsonv2.RejectUnknownMembers(true)); err != nil {
		return claims, fmt.Errorf("the claims are wrong: %w", err)
	}
	if claims.Issued == nil || claims.Expires == nil {
		return claims, errors.New("iat and exp are required")
	}
	at := float64(now.UnixMilli()) / 1000
	switch issued, expires := *claims.Issued, *claims.Expires; {
	case expires-issued > maxEmbedLife.Seconds():
		return claims, fmt.Errorf("it lives longer than %s", maxEmbedLife)
	case issued > at+clockSkew.Seconds():
		return claims, errors.New("iat is in the future")
	case claims.NotBefore != nil && *claims.NotBefore > at+clockSkew.Seconds():
		return claims, errors.New("nbf is in the future")
	case expires <= at:
		return claims, errTokenEnded
	}
	return claims, nil
}

// digestOf is the same only for the same values of the same filters. Each text has its length before it, so that no two
// lists look the same.
func digestOf(values map[string][]string) string {
	hash := sha256.New()
	write := func(text string) {
		_, _ = hash.Write(binary.BigEndian.AppendUint64(nil, uint64(len(text))))
		_, _ = io.WriteString(hash, text)
	}
	for _, id := range slices.Sorted(maps.Keys(values)) {
		write(id)
		_, _ = hash.Write(binary.BigEndian.AppendUint64(nil, uint64(len(values[id]))))
		for _, text := range values[id] {
			write(text)
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}
