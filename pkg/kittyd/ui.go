package kittyd

import (
	"cmp"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/gjchentw/go-kittyd/frontend"
)

// ScaleMode controls how the browser terminal sizes itself inside the viewport.
type ScaleMode string

const (
	// ScaleFit dynamically resizes terminal cols and rows to fill the viewport using FitAddon.
	ScaleFit ScaleMode = "fit"
	// ScaleMaximize locks Cols x Rows and computes the largest crisp native fontSize that fits the viewport.
	ScaleMaximize ScaleMode = "maximize"
	// ScaleFixed locks Cols x Rows using FontSize * ScaleRatio, automatically downscaling on tiny viewports.
	ScaleFixed ScaleMode = "fixed"
)

// CursorStyle controls the xterm.js terminal cursor shape.
type CursorStyle string

const (
	// CursorBlock renders a solid block cursor.
	CursorBlock CursorStyle = "block"
	// CursorUnderline renders an underline cursor.
	CursorUnderline CursorStyle = "underline"
	// CursorBar renders a vertical bar cursor.
	CursorBar CursorStyle = "bar"
)

// RendererMode selects the xterm.js rendering backend.
type RendererMode string

const (
	// RendererAuto uses WebGL when supported and gracefully falls back to DOM rendering.
	RendererAuto RendererMode = "auto"
	// RendererWebGL prefers the WebGL renderer with fallback if unavailable.
	RendererWebGL RendererMode = "webgl"
	// RendererDOM uses the built-in DOM renderer without initializing WebGL.
	RendererDOM RendererMode = "dom"
)

// Theme defines customizable xterm.js terminal colors and optional ANSI 16-color palette entries.
type Theme struct {
	Background          string `json:"background,omitempty"`
	Foreground          string `json:"foreground,omitempty"`
	Cursor              string `json:"cursor,omitempty"`
	CursorAccent        string `json:"cursorAccent,omitempty"`
	SelectionBackground string `json:"selectionBackground,omitempty"`
	SelectionForeground string `json:"selectionForeground,omitempty"`
	Black               string `json:"black,omitempty"`
	Red                 string `json:"red,omitempty"`
	Green               string `json:"green,omitempty"`
	Yellow              string `json:"yellow,omitempty"`
	Blue                string `json:"blue,omitempty"`
	Magenta             string `json:"magenta,omitempty"`
	Cyan                string `json:"cyan,omitempty"`
	White               string `json:"white,omitempty"`
	BrightBlack         string `json:"brightBlack,omitempty"`
	BrightRed           string `json:"brightRed,omitempty"`
	BrightGreen         string `json:"brightGreen,omitempty"`
	BrightYellow        string `json:"brightYellow,omitempty"`
	BrightBlue          string `json:"brightBlue,omitempty"`
	BrightMagenta       string `json:"brightMagenta,omitempty"`
	BrightCyan          string `json:"brightCyan,omitempty"`
	BrightWhite         string `json:"brightWhite,omitempty"`
}

// UIConfig configures browser terminal appearance, fixed-grid scaling, and connection details.
// Zero values preserve v0.2.x defaults.
type UIConfig struct {
	// Title sets the browser window/tab <title> (default "Kittyd Terminal").
	Title string
	// Lang sets the <html lang="..."> attribute (default "zh-Hant").
	Lang string
	// Favicon sets the <link rel="icon" href="..."> URL or data URI (default "data:,").
	Favicon string
	// Cols and Rows lock the logical terminal grid when both are positive (max 500x500).
	// When either is non-positive, the terminal dynamically fits the viewport via FitAddon.
	Cols int
	Rows int
	// ScaleMode selects how the terminal scales (default ScaleFit for dynamic grids, ScaleMaximize for fixed grids).
	ScaleMode ScaleMode
	// ScaleRatio controls viewport fill fraction [0.1, 1.0] in ScaleMaximize or font multiplier [0.25, 4.0] in ScaleFixed.
	ScaleRatio float64
	// FontSize sets the base font size in pixels (default 16, clamped to [6, 128]).
	FontSize int
	// MinFontSize sets the native fontSize floor in pixels before downscale-only CSS fallback (default 10).
	MinFontSize int
	// MaxFontSize caps the computed fontSize in pixels (0 means uncapped up to 128).
	MaxFontSize int
	// FontFamily overrides the terminal CSS font family (default "'Sarasa Fixed TC', monospace").
	FontFamily string
	// LineHeight overrides the terminal line height multiplier (default 1.0, clamped to [0.8, 2.0]).
	LineHeight float64
	// Theme customizes terminal colors; unset Background/Foreground default to #1a1b26 and #a9b1d6.
	Theme Theme
	// CursorStyle sets the cursor shape (default CursorBlock).
	CursorStyle CursorStyle
	// CursorBlink controls cursor blinking when non-nil.
	CursorBlink *bool
	// WSPath sets the relative WebSocket endpoint path (default "/ws").
	WSPath string
	// CloseMessage sets the text written to the terminal when the WebSocket closes.
	CloseMessage string
	// Scrollback sets the scrollback buffer lines when non-nil (0 disables scrollback).
	Scrollback *int
	// Renderer selects the xterm.js renderer backend (default RendererAuto).
	Renderer RendererMode
}

const (
	defaultUITitle        = "Kittyd Terminal"
	defaultUILang         = "zh-Hant"
	defaultUIFavicon      = "data:,"
	defaultUIFontFamily   = "'Sarasa Fixed TC', monospace"
	defaultUIBackground   = "#1a1b26"
	defaultUIForeground   = "#a9b1d6"
	defaultUIWSPath       = "/ws"
	defaultUICloseMessage = "\r\nConnection closed.\r\n"

	defaultUIFontSize    = 16
	defaultUIMinFontSize = 10
	minUIFontSizeBound   = 6
	maxUIFontSizeBound   = 128
	maxUIMinFontBound    = 64
	maxUIGridDim         = 500
	defaultUILineHeight  = 1.0
	minUILineHeight      = 0.8
	maxUILineHeight      = 2.0
)

var (
	cssColorRe    = regexp.MustCompile(`^(?:#[0-9a-fA-F]{3,4}|#[0-9a-fA-F]{6}|#[0-9a-fA-F]{8}|(?:rgb|rgba|hsl|hsla)\([0-9.,%\s/]+\)|[a-zA-Z]{3,20})$`)
	htmlLangRe    = regexp.MustCompile(`<html\s+lang="[^"]*">`)
	htmlTitleRe   = regexp.MustCompile(`<title>[^<]*</title>`)
	htmlFaviconRe = regexp.MustCompile(`<link\s+rel="icon"\s+href="[^"]*"\s*/?>`)
	htmlBgColorRe = regexp.MustCompile(`background-color:\s*#1a1b26;`)
	jsonLineSep   = strings.NewReplacer("\u2028", `\u2028`, "\u2029", `\u2029`)
)

type resolvedUIConfig struct {
	Title        string       `json:"title"`
	Lang         string       `json:"lang"`
	Favicon      string       `json:"-"`
	Cols         int          `json:"cols,omitzero"`
	Rows         int          `json:"rows,omitzero"`
	ScaleMode    ScaleMode    `json:"scaleMode"`
	ScaleRatio   float64      `json:"scaleRatio"`
	FontSize     int          `json:"fontSize"`
	MinFontSize  int          `json:"minFontSize"`
	MaxFontSize  int          `json:"maxFontSize,omitzero"`
	FontFamily   string       `json:"fontFamily"`
	LineHeight   float64      `json:"lineHeight"`
	Theme        Theme        `json:"theme"`
	CursorStyle  CursorStyle  `json:"cursorStyle"`
	CursorBlink  *bool        `json:"cursorBlink,omitempty"`
	WSPath       string       `json:"wsPath"`
	CloseMessage string       `json:"closeMessage"`
	Scrollback   *int         `json:"scrollback,omitempty"`
	Renderer     RendererMode `json:"renderer"`
}

func resolveUIConfig(ui UIConfig) resolvedUIConfig {
	cols, rows := normalizeGrid(ui.Cols, ui.Rows)
	fixedGrid := cols > 0 && rows > 0
	scaleMode := normalizeScaleMode(ui.ScaleMode, fixedGrid)
	scaleRatio := normalizeScaleRatio(ui.ScaleRatio, scaleMode)
	fontSize, minFontSize, maxFontSize := normalizeFontSizes(ui.FontSize, ui.MinFontSize, ui.MaxFontSize)

	var scrollback *int
	if ui.Scrollback != nil {
		v := max(*ui.Scrollback, 0)
		scrollback = &v
	}

	var cursorBlink *bool
	if ui.CursorBlink != nil {
		v := *ui.CursorBlink
		cursorBlink = &v
	}

	return resolvedUIConfig{
		Title:        cmp.Or(strings.TrimSpace(ui.Title), defaultUITitle),
		Lang:         cmp.Or(strings.TrimSpace(ui.Lang), defaultUILang),
		Favicon:      sanitizeFavicon(ui.Favicon),
		Cols:         cols,
		Rows:         rows,
		ScaleMode:    scaleMode,
		ScaleRatio:   scaleRatio,
		FontSize:     fontSize,
		MinFontSize:  minFontSize,
		MaxFontSize:  maxFontSize,
		FontFamily:   cmp.Or(strings.TrimSpace(ui.FontFamily), defaultUIFontFamily),
		LineHeight:   normalizeLineHeight(ui.LineHeight),
		Theme:        sanitizeTheme(ui.Theme),
		CursorStyle:  normalizeCursorStyle(ui.CursorStyle),
		CursorBlink:  cursorBlink,
		WSPath:       sanitizeWSPath(ui.WSPath),
		CloseMessage: cmp.Or(ui.CloseMessage, defaultUICloseMessage),
		Scrollback:   scrollback,
		Renderer:     normalizeRenderer(ui.Renderer),
	}
}

func normalizeGrid(cols, rows int) (normCols, normRows int) {
	if cols <= 0 || rows <= 0 {
		return 0, 0
	}
	return min(cols, maxUIGridDim), min(rows, maxUIGridDim)
}

func normalizeScaleMode(mode ScaleMode, fixedGrid bool) ScaleMode {
	switch mode {
	case ScaleFit, ScaleMaximize, ScaleFixed:
		if !fixedGrid {
			return ScaleFit
		}
		return mode
	default:
		if fixedGrid {
			return ScaleMaximize
		}
		return ScaleFit
	}
}

func normalizeScaleRatio(ratio float64, mode ScaleMode) float64 {
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio <= 0 {
		return 1.0
	}
	switch mode {
	case ScaleMaximize:
		return min(max(ratio, 0.1), 1.0)
	case ScaleFixed:
		return min(max(ratio, 0.25), 4.0)
	default:
		return 1.0
	}
}

func normalizeFontSizes(fontSize, minFontSize, maxFontSize int) (normFont, normMin, normMax int) {
	if fontSize <= 0 {
		fontSize = defaultUIFontSize
	}
	fontSize = min(max(fontSize, minUIFontSizeBound), maxUIFontSizeBound)

	if minFontSize <= 0 {
		minFontSize = defaultUIMinFontSize
	}
	minFontSize = min(max(minFontSize, minUIFontSizeBound), maxUIMinFontBound)

	if maxFontSize > 0 {
		maxFontSize = min(max(maxFontSize, minFontSize), maxUIFontSizeBound)
	} else {
		maxFontSize = 0
	}
	return fontSize, minFontSize, maxFontSize
}

func normalizeLineHeight(lh float64) float64 {
	if math.IsNaN(lh) || math.IsInf(lh, 0) || lh <= 0 {
		return defaultUILineHeight
	}
	return min(max(lh, minUILineHeight), maxUILineHeight)
}

func normalizeCursorStyle(style CursorStyle) CursorStyle {
	switch style {
	case CursorBlock, CursorUnderline, CursorBar:
		return style
	default:
		return CursorBlock
	}
}

func normalizeRenderer(r RendererMode) RendererMode {
	switch r {
	case RendererAuto, RendererWebGL, RendererDOM:
		return r
	default:
		return RendererAuto
	}
}

func sanitizeCSSColor(raw, fallback string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !cssColorRe.MatchString(trimmed) {
		return fallback
	}
	return trimmed
}

func sanitizeTheme(t Theme) Theme {
	return Theme{
		Background:          sanitizeCSSColor(t.Background, defaultUIBackground),
		Foreground:          sanitizeCSSColor(t.Foreground, defaultUIForeground),
		Cursor:              sanitizeCSSColor(t.Cursor, ""),
		CursorAccent:        sanitizeCSSColor(t.CursorAccent, ""),
		SelectionBackground: sanitizeCSSColor(t.SelectionBackground, ""),
		SelectionForeground: sanitizeCSSColor(t.SelectionForeground, ""),
		Black:               sanitizeCSSColor(t.Black, ""),
		Red:                 sanitizeCSSColor(t.Red, ""),
		Green:               sanitizeCSSColor(t.Green, ""),
		Yellow:              sanitizeCSSColor(t.Yellow, ""),
		Blue:                sanitizeCSSColor(t.Blue, ""),
		Magenta:             sanitizeCSSColor(t.Magenta, ""),
		Cyan:                sanitizeCSSColor(t.Cyan, ""),
		White:               sanitizeCSSColor(t.White, ""),
		BrightBlack:         sanitizeCSSColor(t.BrightBlack, ""),
		BrightRed:           sanitizeCSSColor(t.BrightRed, ""),
		BrightGreen:         sanitizeCSSColor(t.BrightGreen, ""),
		BrightYellow:        sanitizeCSSColor(t.BrightYellow, ""),
		BrightBlue:          sanitizeCSSColor(t.BrightBlue, ""),
		BrightMagenta:       sanitizeCSSColor(t.BrightMagenta, ""),
		BrightCyan:          sanitizeCSSColor(t.BrightCyan, ""),
		BrightWhite:         sanitizeCSSColor(t.BrightWhite, ""),
	}
}

func sanitizeFavicon(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\t \"'<>") {
		return defaultUIFavicon
	}
	lower := strings.ToLower(trimmed)
	switch {
	case lower == "data:,":
		return trimmed
	case strings.HasPrefix(lower, "data:image/"):
		return trimmed
	case strings.HasPrefix(lower, "https://"), strings.HasPrefix(lower, "http://"):
		return trimmed
	case strings.HasPrefix(trimmed, "/"), strings.HasPrefix(trimmed, "./"):
		return trimmed
	default:
		return defaultUIFavicon
	}
}

func sanitizeWSPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultUIWSPath
	}
	if strings.Contains(trimmed, "://") || strings.ContainsAny(trimmed, " \t\r\n?#") {
		return defaultUIWSPath
	}
	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}
	return trimmed
}

func injectIndexHTML(rawHTML []byte, ui resolvedUIConfig) ([]byte, error) {
	jsonBytes, err := json.Marshal(ui)
	if err != nil {
		return nil, fmt.Errorf("marshal kittyd UI config: %w", err)
	}
	safeJSON := jsonLineSep.Replace(string(jsonBytes))
	configScript := `<script id="kittyd-config" type="application/json">` + safeJSON + `</script>`

	doc := string(rawHTML)
	doc = htmlLangRe.ReplaceAllLiteralString(doc, `<html lang="`+html.EscapeString(ui.Lang)+`">`)
	doc = htmlTitleRe.ReplaceAllLiteralString(doc, `<title>`+html.EscapeString(ui.Title)+`</title>`)
	doc = htmlFaviconRe.ReplaceAllLiteralString(doc, `<link rel="icon" href="`+html.EscapeString(ui.Favicon)+`" />`)
	doc = htmlBgColorRe.ReplaceAllLiteralString(doc, `background-color: `+ui.Theme.Background+`;`)

	const configPlaceholder = `<!--KITTYD_CONFIG-->`
	if strings.Contains(doc, configPlaceholder) {
		doc = strings.Replace(doc, configPlaceholder, configScript, 1)
	} else if before, after, ok := strings.Cut(doc, "</head>"); ok {
		doc = before + "    " + configScript + "\n  </head>" + after
	} else {
		doc += "\n" + configScript
	}
	return []byte(doc), nil
}

// RenderIndexHTML reads index.html from Config.Dist (or embedded frontend assets when nil)
// and returns the HTML document with Config.UI safely injected.
func (cfg Config) RenderIndexHTML() ([]byte, error) {
	dist := cfg.Dist
	if dist == nil {
		dist = frontend.GetFileSystem()
	}
	f, err := dist.Open("/index.html")
	if err != nil {
		return nil, fmt.Errorf("open index.html: %w", err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			cfg.logger().Printf("Failed to close index.html: %v", cerr)
		}
	}()
	raw, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("read index.html: %w", err)
	}
	return injectIndexHTML(raw, resolveUIConfig(cfg.UI))
}

// HandleIndex serves the rendered index.html with Config.UI injected.
// Downstream applications mounting a custom root route ("/") can delegate directly to HandleIndex.
func (cfg Config) HandleIndex(c *gin.Context) {
	rendered, err := cfg.RenderIndexHTML()
	if err != nil {
		cfg.logger().Printf("Failed to render index.html: %v", err)
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", rendered)
}
