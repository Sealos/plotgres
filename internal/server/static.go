package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
)

const (
	indexFile = "index.html"
	// hashedAssets is where Vite puts files whose name changes with their content.
	hashedAssets = "assets/"
)

// identity is the name of no encoding in Accept-Encoding.
const identity = "identity"

// encodings are in order of preference.
var encodings = []struct{ name, suffix string }{{"br", ".br"}, {"gzip", ".gz"}}

type variant struct {
	file     string
	encoding string
	etag     string
	size     int64
	// content is there only if it is not that of the file, see placeBelow.
	content []byte
}

// asset is one file of the web app and its compressed copies. Only metadata is
// kept; content is read from the binary for each request. Pages below a path are
// the exception: they are made at the start.
type asset struct {
	contentType  string
	cacheControl string
	plain        variant
	compressed   []variant
}

type staticFiles struct {
	files fs.FS
	// path is the one below which Plotgres is, or empty.
	path   string
	assets map[string]asset
}

// newWebApp serves a Vite build, and returns the routes of the page for visitors. A nil
// WebApp means the binary was built without the web app.
func newWebApp(options Options) (http.Handler, []Route, error) {
	if options.WebApp == nil {
		return readOnly(func(w http.ResponseWriter, r *http.Request) {
			WriteError(w, r, http.StatusNotFound, "web_app_missing", "This binary was built without the web app.")
		}), nil, nil
	}
	s, err := newStaticFiles(options.WebApp, options.PublicAddress.Path())
	if err != nil {
		return nil, nil, err
	}
	shared := s.sharedPages(options)
	return readOnly(s.find), shared, nil
}

func newStaticFiles(files fs.FS, below string) (*staticFiles, error) {
	s := &staticFiles{files: files, path: below, assets: map[string]asset{}}
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path.Ext(name) == ".br" || path.Ext(name) == ".gz" {
			return err
		}
		a, err := s.describe(name)
		s.assets[name] = a
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the web app: %w", err)
	}
	for _, name := range []string{indexFile, sharedFile} {
		if _, ok := s.assets[name]; !ok {
			return nil, fmt.Errorf("the web app has no %s", name)
		}
	}
	return s, nil
}

func readOnly(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			methodNotAllowed(w, r, http.MethodGet, http.MethodHead)
			return
		}
		next(w, r)
	})
}

func (s *staticFiles) describe(name string) (asset, error) {
	a := asset{contentType: mime.TypeByExtension(path.Ext(name)), cacheControl: "no-cache"}
	if a.contentType == "" {
		a.contentType = "application/octet-stream"
	}
	if strings.HasPrefix(name, hashedAssets) {
		a.cacheControl = "public, max-age=31536000, immutable"
	}
	if s.path != "" && path.Ext(name) == ".html" {
		err := s.placeBelow(name, &a)
		return a, err
	}
	var err error
	if a.plain, err = s.variant(name, ""); err != nil {
		return asset{}, err
	}
	for _, encoding := range encodings {
		if _, err := fs.Stat(s.files, name+encoding.suffix); err != nil {
			continue
		}
		v, err := s.variant(name+encoding.suffix, encoding.name)
		if err != nil {
			return asset{}, err
		}
		a.compressed = append(a.compressed, v)
	}
	return a, nil
}

func (s *staticFiles) variant(file, encoding string) (variant, error) {
	f, err := s.files.Open(file)
	if err != nil {
		return variant{}, err
	}
	defer func() { _ = f.Close() }()
	hash := sha256.New()
	size, err := io.Copy(hash, f)
	if err != nil {
		return variant{}, err
	}
	return variant{file: file, encoding: encoding, etag: etagOf(hash), size: size}, nil
}

func etagOf(hash hash.Hash) string { return `"` + hex.EncodeToString(hash.Sum(nil)[:16]) + `"` }

func (s *staticFiles) find(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	a, ok := s.assets[name]
	if !ok {
		// A name with an extension is a missing file, and answering it with HTML
		// would hide the mistake. Page loads are the exception: they ask for HTML,
		// and client routes can contain names such as public.users.
		isPage := path.Ext(name) == "" || strings.Contains(r.Header.Get("Accept"), "text/html")
		if strings.HasPrefix(name, hashedAssets) || !isPage {
			notFound(w, r)
			return
		}
		a = s.assets[indexFile]
	}
	s.serve(w, r, a)
}

func (s *staticFiles) serve(w http.ResponseWriter, r *http.Request, a asset) {
	v := a.plain
	for _, candidate := range a.compressed {
		if acceptsEncoding(r, candidate.encoding) {
			v = candidate
			break
		}
	}

	h := w.Header()
	if v.encoding == "" && !acceptsEncoding(r, identity) {
		h.Set("Vary", "Accept-Encoding")
		WriteError(w, r, http.StatusNotAcceptable, "encoding_not_acceptable", "This file is not available in an accepted encoding.")
		return
	}
	h.Set("Cache-Control", a.cacheControl)
	h.Set("Vary", "Accept-Encoding")
	if a.cacheControl != "no-store" {
		h.Set("ETag", v.etag)
	}
	if h.Get("ETag") != "" && matchesETag(strings.Join(r.Header.Values("If-None-Match"), ","), v.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", a.contentType)
	h.Set("Content-Length", strconv.FormatInt(v.size, 10))
	if v.encoding != "" {
		h.Set("Content-Encoding", v.encoding)
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	if v.content != nil {
		_, _ = w.Write(v.content)
		return
	}
	f, err := s.files.Open(v.file)
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	defer func() { _ = f.Close() }()
	_, _ = io.Copy(w, f)
}

// acceptsEncoding reads Accept-Encoding. "*" stands for every encoding that is
// not listed, and identity is accepted unless it is excluded.
func acceptsEncoding(r *http.Request, encoding string) bool {
	accepted := encoding == identity
	for item := range strings.SplitSeq(strings.Join(r.Header.Values("Accept-Encoding"), ","), ",") {
		parts := strings.Split(item, ";")
		name := strings.TrimSpace(parts[0])
		listed := strings.EqualFold(name, encoding)
		if !listed && name != "*" {
			continue
		}
		accepted = true
		for _, parameter := range parts[1:] {
			key, value, _ := strings.Cut(parameter, "=")
			if strings.EqualFold(strings.TrimSpace(key), "q") {
				quality, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
				accepted = err == nil && quality > 0
			}
		}
		if listed {
			return accepted
		}
	}
	return accepted
}

func matchesETag(header, etag string) bool {
	for item := range strings.SplitSeq(header, ",") {
		// Proxies that recompress responses weaken the tag.
		if item = strings.TrimSpace(item); item == "*" || strings.TrimPrefix(item, "W/") == etag {
			return true
		}
	}
	return false
}
