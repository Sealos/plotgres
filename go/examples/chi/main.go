// An application with chi that has Plotgres at /analytics/.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	plotgres "github.com/Sealos/plotgres/go"
)

func main() {
	analytics, err := plotgres.New(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	defer analytics.Close()

	router := chi.NewRouter()
	router.Mount("/analytics", analytics)
	router.Group(func(own chi.Router) {
		own.Use(middleware.Compress(5), middleware.Recoverer)
		own.Get("/hello", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "Hello from the application") })
	})
	server := &http.Server{Addr: ":8080", Handler: router, ReadHeaderTimeout: 10 * time.Second}
	log.Print(server.ListenAndServe())
}
