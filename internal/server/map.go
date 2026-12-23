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

// MapRoute tells the web app where the pictures below a map are. Visitors with a public link need it too, and it
// says nothing that their browser would not send to the server of the pictures. tilesURL is empty if there is none.
func MapRoute(tilesURL, attribution string) Route {
	return Route{Method: http.MethodGet, Path: "/api/map", Access: Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusOK, struct {
			TilesURL    string `json:"tiles_url"`
			Attribution string `json:"attribution"`
		}{tilesURL, attribution})
	})}
}
