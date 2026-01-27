package kittyd

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestNew(t *testing.T) {
	factory := func() (Terminal, error) {
		return nil, nil
	}
	k := New(factory)
	assert.NotNil(t, k)
	_, ok := k.(*kittyd)
	assert.True(t, ok)
}

func TestFeatures(t *testing.T) {
	factory := func() (Terminal, error) {
		return nil, nil
	}
	k := New(factory)
	f := Features(k)
	assert.NotNil(t, f)

	routes := f.GetRoutes()
	// We expect 2 routes: /ws and /dist/*filepath
	assert.Len(t, routes, 2)

	foundWS := false
	foundDist := false
	for _, r := range routes {
		if r.Path == "/ws" && r.Method == "GET" {
			foundWS = true
		}
		if r.Path == "/dist/*filepath" && r.Method == "GET" {
			foundDist = true
		}
	}
	assert.True(t, foundWS, "WS route not found")
	assert.True(t, foundDist, "Dist route not found")
}

func TestDistHandler(t *testing.T) {
	// Setup gin in test mode
	gin.SetMode(gin.TestMode)

	factory := func() (Terminal, error) {
		return nil, nil
	}
	k := New(factory)

	// Create a test request to /dist/index.html
	// Note: since we embed the frontend, we expect index.html to exist in the embedded FS if it was built.
	// If it's empty/mock, it might 404, but we want to see the handler respond.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/dist/index.html", nil)
	c.Params = []gin.Param{{Key: "filepath", Value: "/index.html"}}

	k.Dist(c)

	// If the file exists in embedded FS, we should get 200 or 404 depending on build state.
	// At minimum, we check that it doesn't panic and returns a valid HTTP response.
	assert.Contains(t, []int{http.StatusOK, http.StatusNotFound}, w.Code)
}

func TestWSHandlerBasic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	factory := func() (Terminal, error) {
		return nil, nil
	}
	k := New(factory)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	// Normal HTTP request to WS handler should fail with "not a websocket handshake"
	c.Request = httptest.NewRequest("GET", "/ws", nil)

	// This shouldn't panic
	assert.NotPanics(t, func() {
		k.WS(c)
	})

	// WebSocket upgrade fails on normal HTTP Request
	assert.Equal(t, http.StatusBadRequest, w.Code)
}
