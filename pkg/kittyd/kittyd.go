package kittyd

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/ginmills/ginmill"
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
	cfg       Config
	indexHTML []byte
}

// New creates a new IKittyd instance
func New(cfg Config) IKittyd {
	resolved := getConfig(cfg)
	rendered, err := resolved.RenderIndexHTML()
	if err != nil {
		rendered = nil
	}
	return &kittyd{
		cfg:       resolved,
		indexHTML: rendered,
	}
}

// WS implementation for IKittyd
func (k *kittyd) WS(c *gin.Context) {
	k.cfg.HandleWebsocket(c)
}

// Dist implementation for IKittyd
func (k *kittyd) Dist(c *gin.Context) {
	if len(k.indexHTML) > 0 && isDistIndexPath(c.Request.URL.Path) {
		c.Data(http.StatusOK, "text/html; charset=utf-8", k.indexHTML)
		return
	}
	k.cfg.HandleDist(c)
}

// Features returns ginmill.Features for kittyd
func Features(k IKittyd) *ginmill.Features {
	r := gin.New()

	r.GET("/ws", k.WS)
	// We use /dist/*filepath to match the frontend expectations or standard static serving
	r.GET("/dist/*filepath", k.Dist)

	return ginmill.NewFeatures(r.Routes())
}
