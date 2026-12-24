package server

import (
	"context"
	"net/http"
	"strings"
)

const (
	// sharedFile is the page for visitors with a public link. It is a small app of its own.
	sharedFile = "shared.html"
	// sharedPath shows it by itself, and embedPath inside of other sites. The link is in the
	// fragment of the address, which browsers send to nobody.
	sharedPath = "/shared"
	embedPath  = "/embed"
	// signedPath shows a dashboard inside of other sites that sign a token for each visitor. It is
	// in the fragment too.
	signedPath = "/embed/signed"
)

// noFrames is the directive that keeps every site from showing a page in a frame.
const noFrames = "frame-ancestors 'none'"

// frameableBy returns policy for a page that these sites may show in a frame. An origin must have the form that config.Origin gives it.
func frameableBy(policy string, origins []string) string {
	if len(origins) == 0 {
		return policy
	}
	return strings.Replace(policy, noFrames, "frame-ancestors "+strings.Join(origins, " "), 1)
}

// sharedPages returns the routes of the page for visitors. It is the same for everyone, so
// it says nothing about whether a link works.
func (s *staticFiles) sharedPages(options Options) []Route {
	page := s.assets[sharedFile]
	page.cacheControl = "no-store" // Who may show it in a frame can change at any time.
	delete(s.assets, sharedFile)
	serve := func(origins func(context.Context) []string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Security-Policy", frameableBy(allowImages(contentSecurityPolicy, options.ImageOrigin), origins(r.Context())))
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("X-Robots-Tag", "noindex, nofollow")
			s.serve(w, r, page)
		})
	}
	nobody := func(context.Context) []string { return nil }
	embedders := func(origins func(context.Context) []string) func(context.Context) []string {
		return func(ctx context.Context) []string {
			if origins == nil || options.Started != nil && !options.Started() {
				return nil
			}
			return origins(ctx)
		}
	}
	return []Route{
		{Method: http.MethodGet, Path: sharedPath, Access: PublicLink, Handler: serve(nobody)},
		{Method: http.MethodGet, Path: embedPath, Access: PublicLink, Handler: serve(embedders(options.EmbedOrigins))},
		{Method: http.MethodGet, Path: signedPath, Access: PublicLink, Handler: serve(embedders(options.SignedEmbedOrigins))},
	}
}
