package kittyd

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/ginmills/ginmill"
	"github.com/gjchentw/go-kittyd/frontend"
)

// IKittyd describes the features of kittyd server
type IKittyd interface {
	// WS for GET /ws (WebSocket terminal)
	WS(c *gin.Context)
	// Dist for GET /dist/*filepath (Ghostty assets)
	Dist(c *gin.Context)
}

// kittyd handles the terminal sessions and assets
type kittyd struct {
	factory SessionFactory
}

// New creates a new IKittyd instance
func New(factory SessionFactory) IKittyd {
	return &kittyd{
		factory: factory,
	}
}

// WS implementation for IKittyd
func (k *kittyd) WS(c *gin.Context) {
	handleWebsocket(c.Writer, c.Request, k.factory)
}

// Dist implementation for IKittyd
func (k *kittyd) Dist(c *gin.Context) {
	// Strip the "/dist" prefix for the file server
	staticServer := http.StripPrefix("/dist", http.FileServer(frontend.GetFileSystem()))
	staticServer.ServeHTTP(c.Writer, c.Request)
}

// Features returns ginnill.Features for kittyd
func Features(k IKittyd) *ginmill.Features {
	r := gin.New()

	r.GET("/ws", k.WS)
	// We use /dist/*filepath to match the frontend expectations or standard static serving
	r.GET("/dist/*filepath", k.Dist)

	return ginmill.NewFeatures(r.Routes())
}
