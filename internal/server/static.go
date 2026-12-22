package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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

// encodings are in order of preference.
var encodings = []struct{ name, suffix string }{{"br", ".br"}, {"gzip", ".gz"}}

type variant struct {
	file     string
	encoding string
	etag     string
	size     int64
}

// asset is one file of the web app and its compressed copies. Only metadata is
// kept; content is read from the binary for each request.
type asset struct {
	contentType  string
	cacheControl string
	plain        variant
	compressed   []variant
}

type staticFiles struct {
	files  fs.FS
	assets map[string]asset
}

// newStaticFiles serves a Vite build. A nil files means the binary was built
// without the web app.
func newStaticFiles(files fs.FS) (http.Handler, error) {
	if files == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			WriteError(w, r, http.StatusNotFound, "web_app_missing", "This binary was built without the web app.")
		}), nil
	}
	s := &staticFiles{files: files, assets: map[string]asset{}}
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
	if _, ok := s.assets[indexFile]; !ok {
		return nil, fmt.Errorf("the web app has no %s", indexFile)
	}
	return s, nil
}

func (s *staticFiles) describe(name string) (asset, error) {
	a := asset{contentType: mime.TypeByExtension(path.Ext(name)), cacheControl: "no-cache"}
	if a.contentType == "" {
		a.contentType = "application/octet-stream"
	}
	if strings.HasPrefix(name, hashedAssets) {
		a.cacheControl = "public, max-age=31536000, immutable"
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
	return variant{file, encoding, `"` + hex.EncodeToString(hash.Sum(nil)[:16]) + `"`, size}, nil
}

func (s *staticFiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		WriteError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "This address does not accept that method.")
		return
	}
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
	h.Set("Cache-Control", a.cacheControl)
	h.Set("ETag", v.etag)
	h.Set("Vary", "Accept-Encoding")
	if matchesETag(r.Header.Get("If-None-Match"), v.etag) {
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
	f, err := s.files.Open(v.file)
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	defer func() { _ = f.Close() }()
	_, _ = io.Copy(w, f)
}

func acceptsEncoding(r *http.Request, encoding string) bool {
	for item := range strings.SplitSeq(strings.Join(r.Header.Values("Accept-Encoding"), ","), ",") {
		name, parameters, _ := strings.Cut(item, ";")
		if !strings.EqualFold(strings.TrimSpace(name), encoding) {
			continue
		}
		quality, found := strings.CutPrefix(strings.TrimSpace(parameters), "q=")
		if !found {
			return true
		}
		q, err := strconv.ParseFloat(quality, 64)
		return err == nil && q > 0
	}
	return false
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
