package kittyd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

func TestNew(t *testing.T) {
	t.Parallel()

	cfg := Config{
		SessionFactory: func() (Terminal, error) {
			return NewEchoTerminal(), nil
		},
	}
	k := New(cfg)
	require.NotNil(t, k)
	_, ok := k.(*kittyd)
	assert.True(t, ok)
}

func TestFeatures(t *testing.T) {
	t.Parallel()

	cfg := Config{
		SessionFactory: func() (Terminal, error) {
			return NewEchoTerminal(), nil
		},
	}
	k := New(cfg)
	f := Features(k)
	require.NotNil(t, f)

	routes := f.GetRoutes()
	require.Len(t, routes, 2)

	foundWS := false
	foundDist := false
	for _, r := range routes {
		if r.Path == "/ws" && r.Method == http.MethodGet {
			foundWS = true
		}
		if r.Path == "/dist/*filepath" && r.Method == http.MethodGet {
			foundDist = true
		}
	}
	assert.True(t, foundWS, "WS route not found")
	assert.True(t, foundDist, "Dist route not found")
}

func TestDistHandler(t *testing.T) {
	t.Parallel()

	k := New(Config{})

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/dist/", http.NoBody)
	c.Params = []gin.Param{{Key: "filepath", Value: "/"}}

	k.Dist(c)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "<html")
}

func TestWSHandlerBasic(t *testing.T) {
	t.Parallel()

	cfg := Config{
		SessionFactory: func() (Terminal, error) {
			return NewEchoTerminal(), nil
		},
	}
	k := New(cfg)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ws", http.NoBody)

	assert.NotPanics(t, func() {
		k.WS(c)
	})

	assert.Equal(t, http.StatusBadRequest, w.Code)
}
