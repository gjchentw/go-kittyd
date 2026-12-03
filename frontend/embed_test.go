package frontend_test

import (
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gjchentw/go-kittyd/frontend"
)

var (
	htmlAssetRefRe       = regexp.MustCompile(`(?:src|href)="([^"]+)"`)
	cssURLRefRe          = regexp.MustCompile(`url\(["']?([^"')]+)["']?\)`)
	requestModeDefRe     = regexp.MustCompile(`\brequestMode\([A-Za-z_$][\w$]*,[A-Za-z_$][\w$]*\)\{`)
	esbuildDroppedDeclRe = regexp.MustCompile(`void 0\|\|\([A-Za-z_$][\w$]*=\{\}\)`)
)

func readEmbeddedFile(t *testing.T, fsys http.FileSystem, name string) []byte {
	t.Helper()

	f, err := fsys.Open(name)
	require.NoError(t, err, "embedded asset %q should be readable", name)
	defer func() {
		assert.NoError(t, f.Close())
	}()

	data, err := io.ReadAll(f)
	require.NoError(t, err)
	return data
}

func TestGetFileSystem(t *testing.T) {
	t.Parallel()

	fsys := frontend.GetFileSystem()
	require.NotNil(t, fsys)

	htmlBytes := readEmbeddedFile(t, fsys, "index.html")
	html := string(htmlBytes)
	assert.NotEmpty(t, html)
	assert.Contains(t, html, "<html")

	_, err := fsys.Open("does-not-exist.txt")
	require.Error(t, err)

	// Verify every script/stylesheet referenced by index.html is embedded locally
	// and has no external CDN dependencies.
	matches := htmlAssetRefRe.FindAllStringSubmatch(html, -1)
	require.NotEmpty(t, matches, "index.html must reference built JS/CSS assets")

	var checkedJS, checkedCSS, checkedWOFF2 int
	for _, m := range matches {
		ref := m[1]
		if strings.HasPrefix(ref, "data:") {
			continue
		}
		assert.False(t, strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://"),
			"index.html must not depend on external URL %q", ref)

		assetPath, ok := strings.CutPrefix(ref, "/dist/")
		require.True(t, ok, "asset reference %q should start with /dist/", ref)

		assetBytes := readEmbeddedFile(t, fsys, assetPath)
		assert.NotEmpty(t, assetBytes, "asset %q must be non-empty", assetPath)

		if strings.HasSuffix(assetPath, ".js") {
			checkedJS++
		}
		if strings.HasSuffix(assetPath, ".css") {
			checkedCSS++
			cssDir := path.Dir(assetPath)
			for _, u := range cssURLRefRe.FindAllStringSubmatch(string(assetBytes), -1) {
				target := u[1]
				assert.False(t, strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://"),
					"stylesheet %q must not depend on external font CDN %q", assetPath, target)
				resolved := path.Clean(path.Join(cssDir, target))
				fontBytes := readEmbeddedFile(t, fsys, resolved)
				assert.NotEmpty(t, fontBytes, "font chunk %q must be non-empty", resolved)
				if strings.HasSuffix(resolved, ".woff2") {
					checkedWOFF2++
				}
			}
		}
	}

	assert.Positive(t, checkedJS, "at least one JS bundle must be embedded")
	assert.GreaterOrEqual(t, checkedCSS, 3, "xterm CSS plus regular & bold font CSS must be embedded")
	assert.Positive(t, checkedWOFF2, "Sarasa Fixed TC WOFF2 chunks must be embedded")

	licenseBytes := readEmbeddedFile(t, fsys, "fonts/sarasa-fixed-tc/OFL-1.1.txt")
	assert.Contains(t, string(licenseBytes), "SIL Open Font License")
}

func TestEmbeddedJS_NoRequestModeLoweringBug(t *testing.T) {
	t.Parallel()

	fsys := frontend.GetFileSystem()
	require.NotNil(t, fsys)

	html := string(readEmbeddedFile(t, fsys, "index.html"))
	matches := htmlAssetRefRe.FindAllStringSubmatch(html, -1)
	require.NotEmpty(t, matches)

	foundRequestMode := false
	for _, m := range matches {
		assetPath, ok := strings.CutPrefix(m[1], "/dist/")
		if !ok || !strings.HasSuffix(assetPath, ".js") {
			continue
		}

		js := string(readEmbeddedFile(t, fsys, assetPath))
		assert.False(t, esbuildDroppedDeclRe.MatchString(js),
			"embedded bundle %q contains dropped-declaration logical assignment bug (evanw/esbuild#4508)", assetPath)

		loc := requestModeDefRe.FindStringIndex(js)
		if loc == nil {
			continue
		}
		foundRequestMode = true

		end := min(len(js), loc[0]+400)
		snippet := js[loc[0]:end]
		assert.False(t, esbuildDroppedDeclRe.MatchString(snippet),
			"requestMode in %q assigns to undeclared variable: %s", assetPath, snippet)
	}

	assert.True(t, foundRequestMode, "embedded JS bundles must include xterm InputHandler.requestMode definition")
}
