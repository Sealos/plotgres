// Package address says where people open Plotgres. There are two things to know, and to mix them up breaks either the
// security or the links: the origin, which is all that browsers compare, and the whole address, which can have a path.
// So this is a type, and not a text that anyone can add a path to.
package address

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// Origin is what browsers write in the header of this name, such as https://example.com. It never has a path.
type Origin string

// Public is where people open Plotgres, such as https://example.com/analytics. The zero value is for a server that
// nobody told it.
type Public struct {
	origin Origin
	// path begins with a slash and does not end with one. It is empty at the root of the host.
	path string
}

const maxPath = 200

// segment has only what needs no escaping anywhere: not in an address, the Path of a cookie, HTML or a script.
var segment = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)

// The errors go on after the name of a setting. They do not have the value, which could contain a password.
var (
	errForm   = errors.New("must be an address such as https://plotgres.example.com or https://example.com/analytics")
	errQuery  = errors.New("must not have a query or a fragment")
	errASCII  = errors.New("must have an ASCII host; write an international name in its xn-- form")
	errIPv6   = errors.New("has an invalid IPv6 address")
	errPath   = fmt.Errorf("has a path that Plotgres cannot be below: it can have letters, digits, hyphens, underscores, dots and ~, with single slashes between the parts, no part that is only dots, and at most %d characters", maxPath)
	errHealth = errors.New("must not have the path /healthz or /readyz, where the health checks are")
	errKnown  = errors.New("must not have a path that begins with /.well-known, which the standards keep for descriptions of the host")
)

// Parse reads an address as people write it. A slash at the end makes no difference.
func Parse(value string) (Public, error) {
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		return Public{}, errForm
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return Public{}, errQuery
	}
	origin, err := originOf(parsed)
	if err != nil {
		return Public{}, err
	}
	path, err := pathOf(parsed.EscapedPath())
	return Public{origin, path}, err
}

// MustParse is Parse for an address that is certainly right, such as one in a test.
func MustParse(value string) Public {
	p, err := Parse(value)
	if err != nil {
		panic(value + ": the address " + err.Error())
	}
	return p
}

func originOf(parsed *url.URL) (Origin, error) {
	host := strings.ToLower(parsed.Host)
	if strings.ContainsFunc(host, func(r rune) bool { return r > unicode.MaxASCII }) {
		return "", errASCII
	}
	if strings.Contains(parsed.Hostname(), ":") {
		ip, err := netip.ParseAddr(parsed.Hostname())
		if err != nil || ip.Zone() != "" {
			return "", errIPv6
		}
		host = "[" + browserIPv6(ip) + "]"
		if port := parsed.Port(); port != "" {
			host += ":" + port
		}
	}
	// Browsers leave out the default port.
	defaultPort := map[string]string{"http": ":80", "https": ":443"}[parsed.Scheme]
	return Origin(parsed.Scheme + "://" + strings.TrimSuffix(strings.TrimSuffix(host, defaultPort), ":")), nil
}

// browserIPv6 differs from ip.String only in that browsers write no part of an IPv4-mapped address in decimal.
func browserIPv6(ip netip.Addr) string {
	if !ip.Is4In6() {
		return ip.String()
	}
	b := ip.As16()
	return fmt.Sprintf("::ffff:%x:%x", uint16(b[12])<<8|uint16(b[13]), uint16(b[14])<<8|uint16(b[15]))
}

// pathOf reads a path in its escaped form, so that nothing in it is decoded.
func pathOf(escaped string) (string, error) {
	if strings.Trim(escaped, "/") == "" {
		return "", nil
	}
	path := strings.TrimSuffix(escaped, "/")
	if len(path) > maxPath {
		return "", errPath
	}
	for part := range strings.SplitSeq(strings.TrimPrefix(path, "/"), "/") {
		if !segment.MatchString(part) || strings.Trim(part, ".") == "" {
			return "", errPath
		}
	}
	if path == "/healthz" || path == "/readyz" {
		return "", errHealth
	}
	if path == "/.well-known" || strings.HasPrefix(path, "/.well-known/") {
		return "", errKnown
	}
	return path, nil
}

// IsKnown reports whether someone said where people open Plotgres.
func (p Public) IsKnown() bool { return p.origin != "" }

// Origin is for what browsers compare. It is empty if the address is not known.
func (p Public) Origin() Origin { return p.origin }

// Path is what every address of Plotgres on its host begins with, such as /analytics. It is empty at the root.
func (p Public) Path() string { return p.path }

// String returns the whole address without a slash at the end, or nothing if it is not known.
func (p Public) String() string { return string(p.origin) + p.path }

// To returns the whole address of a page or a route, whose path in Plotgres begins with a slash. If the address is not
// known, it is only that path.
func (p Public) To(path string) string { return p.String() + path }

// Hostname is the host without its port.
func (p Public) Hostname() string {
	parsed, err := url.Parse(string(p.origin))
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}

// IsHTTPS reports whether people certainly use HTTPS.
func (p Public) IsHTTPS() bool { return strings.HasPrefix(string(p.origin), "https://") }

// IsPlainHTTP reports whether the operator chose plain HTTP. An address that is not known is taken for one with HTTPS.
func (p Public) IsPlainHTTP() bool { return strings.HasPrefix(string(p.origin), "http://") }

// Cookie returns a cookie that the browser sends only to this Plotgres, and not to what else is on the host.
//
// Browsers accept the prefix __Host- only for the path /, and then no other host of the domain can set the cookie. Below a
// path, __Secure- is what is left: it only makes sure that the cookie came over HTTPS.
func (p Public) Cookie(name, value string, maxAge int, sameSite http.SameSite) *http.Cookie {
	path := p.path
	if path == "" {
		path = "/"
	}
	return &http.Cookie{ //nolint:gosec // Secure is off only when the operator configures an http:// address.
		Name: p.CookieName(name), Value: value, Path: path, MaxAge: maxAge, Secure: !p.IsPlainHTTP(), HttpOnly: true, SameSite: sameSite,
	}
}

// CookieName is the name of such a cookie in a request.
func (p Public) CookieName(name string) string {
	switch {
	case p.IsPlainHTTP():
		return name
	case p.path != "":
		return "__Secure-" + name
	default:
		return "__Host-" + name
	}
}
