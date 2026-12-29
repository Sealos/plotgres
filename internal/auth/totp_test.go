package auth

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/address"
)

// The values are those of RFC 6238, appendix B, of which the last six digits are the code.
func TestCodesOfTheStandard(t *testing.T) {
	secret := []byte("12345678901234567890")
	for seconds, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		if got := codeOf(secret, periodAt(time.Unix(seconds, 0))); got != want {
			t.Errorf("at %d: %s, want %s", seconds, got, want)
		}
	}
}

func TestCodesWorkOnceAndNearTheirTime(t *testing.T) {
	secret, now := []byte("12345678901234567890"), time.Unix(1111111111, 0)
	present := periodAt(now)
	for offset, want := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		period, ok := matchCode(secret, codeOf(secret, present+offset), now, 0)
		if ok != want || ok && period != present+offset {
			t.Errorf("%d periods away: %t", offset, ok)
		}
	}
	if _, ok := matchCode(secret, codeOf(secret, present), now, present); ok {
		t.Error("a code worked twice")
	}
	if _, ok := matchCode(secret, codeOf(secret, present-1), now, present); ok {
		t.Error("a code from before the last one worked")
	}
}

func TestRecoveryCodes(t *testing.T) {
	seen := map[string]bool{}
	for _, code := range newRecoveryCodes() {
		normal := normalizeCode(" " + strings.ToUpper(code) + "\n")
		if !recoveryCode.MatchString(normal) || seen[normal] {
			t.Errorf("code %q", code)
		}
		seen[normal] = true
	}
	if len(seen) != recoveryCodes {
		t.Errorf("%d codes", len(seen))
	}
	if normalizeCode("123 456") != "123456" {
		t.Error("the space that apps show is not removed")
	}
}

func TestAddressForTheApp(t *testing.T) {
	address, err := url.Parse(codeAddress([]byte("12345678901234567890"), "ada+x@example.com", address.MustParse("https://bi.example.com:8443")))
	if err != nil {
		t.Fatal(err)
	}
	if address.Scheme != "otpauth" || address.Host != "totp" || address.Path != "/Plotgres bi.example.com:ada+x@example.com" ||
		address.Query().Get("secret") != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" || address.Query().Get("issuer") != "Plotgres bi.example.com" {
		t.Errorf("address %s", address)
	}
}
