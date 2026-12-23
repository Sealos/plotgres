package signin

import (
	"strings"
	"testing"
)

func TestOnlyPagesOfPlotgresAreReturnedTo(t *testing.T) {
	for _, path := range []string{"/", "/questions/new?connection=1#x", "/a:b", "/a//b"} {
		if got := SafePath(path); got != path {
			t.Errorf("%q becomes %q", path, got)
		}
	}
	for _, path := range []string{
		"", "questions", "https://evil.example", "//evil.example", "///evil.example", `/\evil.example`, `\/evil.example`,
		"/\t/evil.example", "\t//evil.example", "/\n/evil.example", "javascript:alert(1)", "/%zz", " //evil.example", "/" + strings.Repeat("x", maxReturnTo),
	} {
		if got := SafePath(path); got != "/" {
			t.Errorf("%q becomes %q", path, got)
		}
	}
}

func TestAddressesOfAProviderNeedTLS(t *testing.T) {
	for _, test := range []struct {
		address, issuer string
		ok              bool
	}{
		{"https://login.example.com/token", "https://login.example.com", true},
		{"https://other.example.com/token", "https://login.example.com", true},
		{"http://login.example.com/token", "https://login.example.com", false},
		{"http://localhost/token", "https://login.example.com", false},
		{"http://localhost:1234/token", "http://localhost:1234", true},
		{"http://x.localhost/token", "http://localhost:1234", true},
		{"http://localhost.example.com/token", "http://localhost:1234", false},
		{"https://user:password@login.example.com/token", "https://login.example.com", false},
		{"javascript:alert(1)", "http://localhost:1234", false},
		{"/token", "http://localhost:1234", false},
		{"", "https://login.example.com", false},
	} {
		if err := CheckAddress(test.address, test.issuer); (err == nil) != test.ok {
			t.Errorf("%q of %q: %v", test.address, test.issuer, err)
		}
	}
}
