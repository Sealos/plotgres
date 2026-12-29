package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	pathpkg "path"
	"regexp"
	"strings"
)

// Plotgres can be below a path, such as /analytics. Every route and everything else in this package has its path without
// that. belowPath takes it off, and nothing after it has to know.

// wellKnown is where the standards put descriptions of what is on a host, also of what is below a path there. See RFC 8615.
const wellKnown = "/.well-known/"

// belowPath passes the requests below a path on to inside, without the path, and all others to outside.
func belowPath(path string, inside, outside http.Handler) http.Handler {
	if path == "" {
		return inside
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// As it was sent, because the mux reads it like that too: an escaped slash is a part of a name.
		asked := r.URL.EscapedPath()
		route, ok := routeBelow(path, asked)
		// The mux would redirect an address with // or .. to one without the path.
		if !ok || cleanPath(asked) != asked {
			outside.ServeHTTP(w, r)
			return
		}
		next := new(http.Request)
		*next = *r
		next.URL = new(url.URL)
		*next.URL = *r.URL
		if next.URL.RawPath != "" {
			next.URL.RawPath = route
		}
		next.URL.Path, _ = url.PathUnescape(route) // It was read before.
		inside.ServeHTTP(w, next)
	})
}

// routeBelow returns the path of the route that an address below path leads to. The health checks are also at the root of
// the host, because an orchestrator does not know the path.
//
// A description of the host is at the root too, with the path of what it describes at the end: that of
// https://example.com/analytics is https://example.com/.well-known/name/analytics, by RFC 8414 and RFC 9728.
func routeBelow(path, asked string) (string, bool) {
	if route, ok := strings.CutPrefix(asked, path+"/"); ok {
		return "/" + route, true
	}
	if asked == healthPath || asked == readyPath {
		return asked, true
	}
	if about, ok := strings.CutPrefix(asked, wellKnown); ok {
		name, below, _ := strings.Cut(about, "/")
		if below = "/" + below; below == path {
			return wellKnown + name, true
		} else if route, ok := strings.CutPrefix(below, path+"/"); ok {
			return wellKnown + name + "/" + route, true
		}
	}
	return "", false
}

// cleanPath is what the mux redirects to if it differs.
func cleanPath(path string) string {
	if !strings.HasPrefix(path, "/") {
		return "/"
	}
	cleaned := pathpkg.Clean(path)
	if strings.HasSuffix(path, "/") && cleaned != "/" {
		cleaned += "/"
	}
	return cleaned
}

// outsideOf answers what belowPath does not pass on. It redirects the address without the slash at the end, because the
// addresses of the web app begin with one, and what the mux would clean. There is nothing else.
func outsideOf(path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked := r.URL.EscapedPath()
		target := cleanPath(asked)
		if target == path {
			target += "/"
		}
		if _, ok := routeBelow(path, target); !ok || target == asked {
			notFound(w, r)
			return
		}
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusTemporaryRedirect) //nolint:gosec // It begins with the path of Plotgres, so it stays on this host.
	})
}

var (
	// ownAddress is an address in a page of the build. All of them begin at the root, see web/vite.config.ts.
	ownAddress = regexp.MustCompile(`(\s(?:src|href)=")/`)
	pageStart  = regexp.MustCompile(`<html\b`)
)

// placeBelow makes a page for the path below which Plotgres is. Only pages have addresses that begin at the root of the
// host. Scripts and styles find each other from where they are, so that all files whose name is a hash stay as they are.
// The page also tells the web app the path, see web/src/address.ts.
//
// There is no copy with Brotli, which the standard library cannot make. A page has about 1 KB.
func (s *staticFiles) placeBelow(name string, a *asset) error {
	content, err := fs.ReadFile(s.files, name)
	if err != nil {
		return err
	}
	if len(pageStart.FindAllIndex(content, -1)) != 1 {
		return fmt.Errorf("%s is not a page", name)
	}
	// A path has nothing that means something here, see package address.
	content = ownAddress.ReplaceAll(content, []byte("${1}"+s.path+"/"))
	content = pageStart.ReplaceAll(content, []byte(`<html data-path="`+s.path+`"`))
	var compressed bytes.Buffer
	writer, err := gzip.NewWriterLevel(&compressed, gzip.BestCompression)
	if err != nil {
		return err
	}
	if _, err := writer.Write(content); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	a.plain = made(name, "", content)
	a.compressed = []variant{made(name, "gzip", compressed.Bytes())}
	return nil
}

func made(name, encoding string, content []byte) variant {
	hash := sha256.New()
	_, _ = hash.Write(content) // It never fails.
	return variant{file: name, encoding: encoding, etag: etagOf(hash), size: int64(len(content)), content: content}
}
