package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // What every authenticator app uses. HMAC does not need more of it.
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/address"
)

const (
	codePeriod       = 30 * time.Second
	codeSecretLength = 20 // as long as the output of SHA-1, which RFC 4226 recommends
	recoveryCodes    = 10
	recoveryBytes    = 10
)

var (
	base32Text = base32.StdEncoding.WithPadding(base32.NoPadding)

	appCode      = regexp.MustCompile(`^[0-9]{6}$`)
	recoveryCode = regexp.MustCompile(`^[a-z2-7]{16}$`)
)

// periodAt is the number of the period in which a code is shown, from RFC 6238.
func periodAt(now time.Time) int64 { return now.Unix() / int64(codePeriod.Seconds()) }

// codeOf returns the code of a period, from RFC 4226.
func codeOf(secret []byte, period int64) string {
	mac := hmac.New(sha1.New, secret)
	mac.Write(binary.BigEndian.AppendUint64(nil, uint64(period))) //nolint:gosec // Never negative.
	sum := mac.Sum(nil)
	start := sum[len(sum)-1] & 0xf
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[start:])&0x7fffffff)%1_000_000)
}

// matchCode returns the period of a code. That before and after the present one count too, for
// clocks that are a little wrong, but only after the last one that was used.
func matchCode(secret []byte, code string, now time.Time, last int64) (period int64, ok bool) {
	for candidate := periodAt(now) - 1; candidate <= periodAt(now)+1; candidate++ {
		if subtle.ConstantTimeCompare([]byte(codeOf(secret, candidate)), []byte(code)) == 1 && candidate > last {
			return candidate, true
		}
	}
	return 0, false
}

// wasUsed reports whether a code would still count, had it or a later one not been used already.
func wasUsed(secret []byte, code string, now time.Time, last int64) bool {
	period, ok := matchCode(secret, code, now, 0)
	return ok && period <= last
}

func newCodeSecret() []byte {
	secret := make([]byte, codeSecretLength)
	_, _ = rand.Read(secret) // It never fails.
	return secret
}

// newRecoveryCodes returns codes as people get them. They have 80 random bits, so nobody can
// guess one, also not with their hashes.
func newRecoveryCodes() []string {
	codes := make([]string, recoveryCodes)
	for i := range codes {
		random := make([]byte, recoveryBytes)
		_, _ = rand.Read(random)
		text := strings.ToLower(base32Text.EncodeToString(random))
		codes[i] = strings.Join([]string{text[:4], text[4:8], text[8:12], text[12:]}, "-")
	}
	return codes
}

// normalizeCode removes what apps and people put between the characters.
func normalizeCode(code string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "", "\t", "", "\u00a0", "").Replace(strings.TrimSpace(code)))
}

// codeAddress is what the QR code has. Some people have an account at several installations.
func codeAddress(secret []byte, email string, public address.Public) string {
	issuer := "Plotgres"
	if public.IsKnown() {
		issuer += " " + public.Hostname() + public.Path()
	}
	return "otpauth://totp/" + url.PathEscape(issuer) + ":" + url.PathEscape(email) +
		"?secret=" + base32Text.EncodeToString(secret) + "&issuer=" + url.PathEscape(issuer)
}
