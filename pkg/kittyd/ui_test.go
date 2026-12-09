package kittyd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type parsedClientUIConfig struct {
	Title        string  `json:"title"`
	Lang         string  `json:"lang"`
	Cols         int     `json:"cols"`
	Rows         int     `json:"rows"`
	ScaleMode    string  `json:"scaleMode"`
	ScaleRatio   float64 `json:"scaleRatio"`
	FontSize     int     `json:"fontSize"`
	MinFontSize  int     `json:"minFontSize"`
	MaxFontSize  int     `json:"maxFontSize"`
	FontFamily   string  `json:"fontFamily"`
	LineHeight   float64 `json:"lineHeight"`
	Theme        Theme   `json:"theme"`
	CursorStyle  string  `json:"cursorStyle"`
	CursorBlink  *bool   `json:"cursorBlink"`
	WSPath       string  `json:"wsPath"`
	CloseMessage string  `json:"closeMessage"`
	Scrollback   *int    `json:"scrollback"`
	Renderer     string  `json:"renderer"`
}

func extractKittydConfigJSON(t *testing.T, htmlDoc string) parsedClientUIConfig {
	t.Helper()
	const startTag = `<script id="kittyd-config" type="application/json">`
	const endTag = `</script>`

	_, after, ok := strings.Cut(htmlDoc, startTag)
	require.True(t, ok, "rendered HTML must contain %s", startTag)
	payload, _, ok := strings.Cut(after, endTag)
	require.True(t, ok, "kittyd-config script tag must be closed")

	var parsed parsedClientUIConfig
	require.NoError(t, json.Unmarshal([]byte(payload), &parsed))
	return parsed
}

func TestRenderIndexHTML_ZeroValueDefaults(t *testing.T) {
	t.Parallel()

	htmlBytes, err := (Config{}).RenderIndexHTML()
	require.NoError(t, err)
	doc := string(htmlBytes)

	assert.Contains(t, doc, `<html lang="zh-Hant">`)
	assert.Contains(t, doc, `<title>Kittyd Terminal</title>`)
	assert.Contains(t, doc, `<link rel="icon" href="data:," />`)
	assert.Contains(t, doc, `background-color: #1a1b26;`)

	cfg := extractKittydConfigJSON(t, doc)
	assert.Equal(t, "Kittyd Terminal", cfg.Title)
	assert.Equal(t, "zh-Hant", cfg.Lang)
	assert.Equal(t, 0, cfg.Cols)
	assert.Equal(t, 0, cfg.Rows)
	assert.Equal(t, string(ScaleFit), cfg.ScaleMode)
	assert.InDelta(t, 1.0, cfg.ScaleRatio, 1e-9)
	assert.Equal(t, 16, cfg.FontSize)
	assert.Equal(t, 10, cfg.MinFontSize)
	assert.Equal(t, 0, cfg.MaxFontSize)
	assert.Equal(t, "'Sarasa Fixed TC', monospace", cfg.FontFamily)
	assert.InDelta(t, 1.0, cfg.LineHeight, 1e-9)
	assert.Equal(t, "#1a1b26", cfg.Theme.Background)
	assert.Equal(t, "#a9b1d6", cfg.Theme.Foreground)
	assert.Equal(t, string(CursorBlock), cfg.CursorStyle)
	assert.Nil(t, cfg.CursorBlink)
	assert.Equal(t, "/ws", cfg.WSPath)
	assert.Equal(t, "\r\nConnection closed.\r\n", cfg.CloseMessage)
	assert.Nil(t, cfg.Scrollback)
	assert.Equal(t, string(RendererAuto), cfg.Renderer)
}

func TestRenderIndexHTML_FullCustomConfig(t *testing.T) {
	t.Parallel()

	blink := true
	scrollback := 0
	cfg := Config{
		UI: UIConfig{
			Title:       "go-qkmj — 台灣十六張麻將",
			Lang:        "zh-TW",
			Favicon:     "https://example.com/qkmj.ico",
			Cols:        80,
			Rows:        24,
			ScaleMode:   ScaleMaximize,
			ScaleRatio:  0.98,
			FontSize:    18,
			MinFontSize: 12,
			MaxFontSize: 48,
			FontFamily:  "'Sarasa Fixed TC', monospace",
			LineHeight:  1.05,
			Theme: Theme{
				Background:          "#000000",
				Foreground:          "#e5e5e5",
				Cursor:              "#ffcc00",
				SelectionBackground: "rgba(255, 255, 255, 0.25)",
				Red:                 "#ff5555",
				BrightGreen:         "#50fa7b",
			},
			CursorStyle:  CursorUnderline,
			CursorBlink:  &blink,
			WSPath:       "term/ws",
			CloseMessage: "\r\n連線已關閉。\r\n",
			Scrollback:   &scrollback,
			Renderer:     RendererDOM,
		},
	}

	htmlBytes, err := cfg.RenderIndexHTML()
	require.NoError(t, err)
	doc := string(htmlBytes)

	assert.Contains(t, doc, `<html lang="zh-TW">`)
	assert.Contains(t, doc, `<title>go-qkmj — 台灣十六張麻將</title>`)
	assert.Contains(t, doc, `<link rel="icon" href="https://example.com/qkmj.ico" />`)
	assert.Contains(t, doc, `background-color: #000000;`)

	got := extractKittydConfigJSON(t, doc)
	assert.Equal(t, "go-qkmj — 台灣十六張麻將", got.Title)
	assert.Equal(t, 80, got.Cols)
	assert.Equal(t, 24, got.Rows)
	assert.Equal(t, string(ScaleMaximize), got.ScaleMode)
	assert.InDelta(t, 0.98, got.ScaleRatio, 1e-9)
	assert.Equal(t, 18, got.FontSize)
	assert.Equal(t, 12, got.MinFontSize)
	assert.Equal(t, 48, got.MaxFontSize)
	assert.InDelta(t, 1.05, got.LineHeight, 1e-9)
	assert.Equal(t, "#000000", got.Theme.Background)
	assert.Equal(t, "#e5e5e5", got.Theme.Foreground)
	assert.Equal(t, "#ffcc00", got.Theme.Cursor)
	assert.Equal(t, "#ff5555", got.Theme.Red)
	assert.Equal(t, "#50fa7b", got.Theme.BrightGreen)
	assert.Equal(t, string(CursorUnderline), got.CursorStyle)
	require.NotNil(t, got.CursorBlink)
	assert.True(t, *got.CursorBlink)
	assert.Equal(t, "/term/ws", got.WSPath)
	assert.Equal(t, "\r\n連線已關閉。\r\n", got.CloseMessage)
	require.NotNil(t, got.Scrollback)
	assert.Equal(t, 0, *got.Scrollback)
	assert.Equal(t, string(RendererDOM), got.Renderer)
}

func TestRenderIndexHTML_ScaleNormalizationAndClamping(t *testing.T) {
	t.Parallel()

	negScroll := -50
	tests := []struct {
		name      string
		ui        UIConfig
		checkFunc func(t *testing.T, got parsedClientUIConfig)
	}{
		{
			name: "fixed grid defaults to maximize",
			ui:   UIConfig{Cols: 80, Rows: 24},
			checkFunc: func(t *testing.T, got parsedClientUIConfig) {
				t.Helper()
				assert.Equal(t, 80, got.Cols)
				assert.Equal(t, 24, got.Rows)
				assert.Equal(t, string(ScaleMaximize), got.ScaleMode)
				assert.InDelta(t, 1.0, got.ScaleRatio, 1e-9)
			},
		},
		{
			name: "single-sided grid falls back to dynamic fit",
			ui:   UIConfig{Cols: 80, Rows: 0},
			checkFunc: func(t *testing.T, got parsedClientUIConfig) {
				t.Helper()
				assert.Equal(t, 0, got.Cols)
				assert.Equal(t, 0, got.Rows)
				assert.Equal(t, string(ScaleFit), got.ScaleMode)
			},
		},
		{
			name: "maximize clamps scale ratio to [0.1, 1.0]",
			ui:   UIConfig{Cols: 80, Rows: 24, ScaleMode: ScaleMaximize, ScaleRatio: 2.5},
			checkFunc: func(t *testing.T, got parsedClientUIConfig) {
				t.Helper()
				assert.InDelta(t, 1.0, got.ScaleRatio, 1e-9)
			},
		},
		{
			name: "fixed mode preserves scale ratio up to 4.0 and clamps low",
			ui:   UIConfig{Cols: 80, Rows: 24, ScaleMode: ScaleFixed, ScaleRatio: 1.5, MinFontSize: 20, MaxFontSize: 12, Scrollback: &negScroll},
			checkFunc: func(t *testing.T, got parsedClientUIConfig) {
				t.Helper()
				assert.Equal(t, string(ScaleFixed), got.ScaleMode)
				assert.InDelta(t, 1.5, got.ScaleRatio, 1e-9)
				assert.Equal(t, 20, got.MinFontSize)
				assert.Equal(t, 20, got.MaxFontSize)
				require.NotNil(t, got.Scrollback)
				assert.Equal(t, 0, *got.Scrollback)
			},
		},
		{
			name: "invalid enums and oversized grid safely normalized",
			ui: UIConfig{
				Cols:        999,
				Rows:        999,
				ScaleMode:   ScaleMode("bogus"),
				CursorStyle: CursorStyle("bogus"),
				Renderer:    RendererMode("bogus"),
				FontSize:    500,
				LineHeight:  9.0,
			},
			checkFunc: func(t *testing.T, got parsedClientUIConfig) {
				t.Helper()
				assert.Equal(t, 500, got.Cols)
				assert.Equal(t, 500, got.Rows)
				assert.Equal(t, string(ScaleMaximize), got.ScaleMode)
				assert.Equal(t, string(CursorBlock), got.CursorStyle)
				assert.Equal(t, string(RendererAuto), got.Renderer)
				assert.Equal(t, 128, got.FontSize)
				assert.InDelta(t, 2.0, got.LineHeight, 1e-9)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b, err := (Config{UI: tc.ui}).RenderIndexHTML()
			require.NoError(t, err)
			tc.checkFunc(t, extractKittydConfigJSON(t, string(b)))
		})
	}
}

func TestRenderIndexHTML_XSSAndInjectionSanitization(t *testing.T) {
	t.Parallel()

	cfg := Config{
		UI: UIConfig{
			Title:   `</script><img src=x onerror=alert(1)>`,
			Lang:    `zh" onload="alert(1)`,
			Favicon: `javascript:alert(1)`,
			Theme: Theme{
				Background: `red; } body { display: none`,
			},
			WSPath: `https://evil.example/ws`,
		},
	}

	htmlBytes, err := cfg.RenderIndexHTML()
	require.NoError(t, err)
	doc := string(htmlBytes)

	assert.NotContains(t, doc, `<img src=x`)
	assert.Contains(t, doc, `<title>&lt;/script&gt;&lt;img src=x onerror=alert(1)&gt;</title>`)
	assert.Contains(t, doc, `<html lang="zh&#34; onload=&#34;alert(1)">`)
	assert.Contains(t, doc, `<link rel="icon" href="data:," />`)
	assert.Contains(t, doc, `background-color: #1a1b26;`)
	assert.NotContains(t, doc, `display: none`)

	got := extractKittydConfigJSON(t, doc)
	assert.Equal(t, `</script><img src=x onerror=alert(1)>`, got.Title)
	assert.Equal(t, "#1a1b26", got.Theme.Background)
	assert.Equal(t, "/ws", got.WSPath)
}

func TestHandleIndex_SuccessAndMissingIndex(t *testing.T) {
	t.Parallel()

	t.Run("serves rendered index with custom UI", func(t *testing.T) {
		t.Parallel()
		cfg := Config{
			UI: UIConfig{Title: "Custom Index", Cols: 80, Rows: 24},
		}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)

		cfg.HandleIndex(c)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "text/html; charset=utf-8", w.Header().Get("Content-Type"))
		assert.Contains(t, w.Body.String(), `<title>Custom Index</title>`)
		got := extractKittydConfigJSON(t, w.Body.String())
		assert.Equal(t, 80, got.Cols)
		assert.Equal(t, 24, got.Rows)
	})

	t.Run("returns 500 when custom Dist lacks index.html", func(t *testing.T) {
		t.Parallel()
		cfg := Config{
			Dist: http.FS(fstest.MapFS{
				"other.txt": {Data: []byte("hello")},
			}),
		}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)

		cfg.HandleIndex(c)
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}
