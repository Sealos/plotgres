package server

import (
	"net/http"
	"strings"
)

// allowImages returns the content security policy with one more origin for images, or as it is without one. The origin
// must have the form that config.Origin gives it.
func allowImages(policy, origin string) string {
	if origin == "" {
		return policy
	}
	return strings.Replace(policy, "img-src 'self' data:;", "img-src 'self' data: "+origin+";", 1)
}

// MapRoutes tell the web app where the pictures below a map are, which can have a key in their address. Visitors with a
// public link and those of other sites have a route of their own: forVisitors and forEmbedded let only those in whose link or
// token works. tilesURL is empty if there is no such server.
func MapRoutes(tilesURL, attribution string, forVisitors, forEmbedded func(http.Handler) http.Handler) []Route {
	answer := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusOK, struct {
			TilesURL    string `json:"tiles_url"`
			Attribution string `json:"attribution"`
		}{tilesURL, attribution})
	})
	return []Route{
		{Method: http.MethodGet, Path: "/api/map", Access: SignedIn, WhileLooking: true, Handler: answer},
		{Method: http.MethodGet, Path: "/api/public/map", Access: PublicLink, Handler: forVisitors(answer)},
		{Method: http.MethodGet, Path: "/api/embed/map", Access: PublicLink, Handler: forEmbedded(answer)},
	}
}
