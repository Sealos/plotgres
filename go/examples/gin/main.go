// An application with Gin that has Plotgres at /analytics/.
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	plotgres "github.com/Sealos/plotgres/go"
)

func main() {
	analytics, err := plotgres.New(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	defer analytics.Close()

	router := gin.New()
	router.Any("/analytics/*path", gin.WrapH(analytics))
	own := router.Group("/", gin.Logger(), gin.Recovery())
	own.GET("/hello", func(c *gin.Context) { c.String(http.StatusOK, "Hello from the application") })
	log.Print(router.Run(":8080"))
}
