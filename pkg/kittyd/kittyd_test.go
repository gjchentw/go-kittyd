package kittyd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"testing/fstest"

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

func TestDistHandler_InjectsCustomUI(t *testing.T) {
	t.Parallel()

	cfg := Config{
		UI: UIConfig{
			Title: "QKMJ $100",
			Cols:  80,
			Rows:  24,
			Theme: Theme{Background: "#000000"},
		},
	}
	k := New(cfg)
	expected, err := cfg.RenderIndexHTML()
	require.NoError(t, err)

	for _, reqPath := range []string{"/dist/", "/dist/index.html"} {
		t.Run(reqPath, func(t *testing.T) {
			t.Parallel()
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, reqPath, http.NoBody)

			k.Dist(c)

			assert.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, "text/html; charset=utf-8", w.Header().Get("Content-Type"))
			assert.Equal(t, string(expected), w.Body.String())
			assert.Contains(t, w.Body.String(), "<title>QKMJ $100</title>")
		})
	}
}

func TestDistHandler_CustomDistWithoutIndexFallsBack(t *testing.T) {
	t.Parallel()

	cfg := Config{
		Dist: http.FS(fstest.MapFS{
			"hello.txt": {Data: []byte("custom-asset")},
		}),
	}
	k := New(cfg)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/dist/hello.txt", http.NoBody)
	k.Dist(c)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "custom-asset", w.Body.String())

	wRoot := httptest.NewRecorder()
	cRoot, _ := gin.CreateTestContext(wRoot)
	cRoot.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/dist/", http.NoBody)
	k.Dist(cRoot)

	assert.Equal(t, http.StatusOK, wRoot.Code)
	assert.Contains(t, wRoot.Body.String(), "hello.txt")
}
