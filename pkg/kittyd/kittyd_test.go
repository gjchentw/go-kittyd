package kittyd

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestNew(t *testing.T) {
	cfg := Config{
		SessionFactory: func() (Terminal, error) {
			return nil, nil
		},
	}
	k := New(cfg)
	assert.NotNil(t, k)
	_, ok := k.(*kittyd)
	assert.True(t, ok)
}

func TestFeatures(t *testing.T) {
	cfg := Config{
		SessionFactory: func() (Terminal, error) {
			return nil, nil
		},
	}
	k := New(cfg)
	f := Features(k)
	assert.NotNil(t, f)

	routes := f.GetRoutes()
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
	gin.SetMode(gin.TestMode)

	cfg := Config{}
	k := New(cfg)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/dist/index.html", nil)
	c.Params = []gin.Param{{Key: "filepath", Value: "/index.html"}}

	k.Dist(c)

	assert.Contains(t, []int{http.StatusOK, http.StatusNotFound}, w.Code)
}

func TestWSHandlerBasic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := Config{
		SessionFactory: func() (Terminal, error) {
			return nil, nil
		},
	}
	k := New(cfg)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/ws", nil)

	assert.NotPanics(t, func() {
		k.WS(c)
	})

	assert.Equal(t, http.StatusBadRequest, w.Code)
}
