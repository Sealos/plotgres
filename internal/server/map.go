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

// MapRoutes tell the web app where the pictures below a map are, which can have a key in their address. Visitors have a
// route of their own: forVisitors lets only those in whose link works. tilesURL is empty if there is no such server.
func MapRoutes(tilesURL, attribution string, forVisitors func(http.Handler) http.Handler) []Route {
	answer := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusOK, struct {
			TilesURL    string `json:"tiles_url"`
			Attribution string `json:"attribution"`
		}{tilesURL, attribution})
	})
	return []Route{
		{Method: http.MethodGet, Path: "/api/map", Access: SignedIn, Handler: answer},
		{Method: http.MethodGet, Path: "/api/public/map", Access: PublicLink, Handler: forVisitors(answer)},
	}
}
