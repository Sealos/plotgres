// An application with Echo that has Plotgres at /analytics/.
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/labstack/echo/v5"

	plotgres "github.com/Sealos/plotgres/go"
)

func main() {
	analytics, err := plotgres.New(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	defer analytics.Close()

	router := echo.New()
	router.Any("/analytics", echo.WrapHandler(analytics)) // Plotgres redirects it to the address with the slash.
	router.Any("/analytics/*", echo.WrapHandler(analytics))
	router.GET("/hello", func(c *echo.Context) error { return c.String(http.StatusOK, "Hello from the application") })
	log.Print(router.Start(":8080"))
}
