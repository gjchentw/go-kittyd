package frontend

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed dist/*
var distFS embed.FS

// GetFileSystem returns an http.FileSystem serving the embedded xterm.js v6
// frontend assets and offline Sarasa Fixed TC webfont chunks.
// It strips the "dist" prefix so files are served from the root.
func GetFileSystem() http.FileSystem {
	fsys, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(err)
	}
	return http.FS(fsys)
}
