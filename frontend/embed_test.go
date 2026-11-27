package frontend_test

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gjchentw/go-kittyd/frontend"
)

func TestGetFileSystem(t *testing.T) {
	t.Parallel()

	fsys := frontend.GetFileSystem()
	require.NotNil(t, fsys)

	f, err := fsys.Open("index.html")
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, f.Close())
	}()

	content, err := io.ReadAll(f)
	require.NoError(t, err)
	assert.NotEmpty(t, content)
	assert.Contains(t, string(content), "<html")

	_, err = fsys.Open("does-not-exist.txt")
	assert.Error(t, err)
}
