package ui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// dist is the built frontend: Vite writes it from web/, and it is
// committed so that go install builds dotcrate-ui without Node (ADR 0013).
//
//go:embed all:dist
var dist embed.FS

// page is dist without its folder name: index.html and assets/.
var page = func() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}()

// assetTypes are the content types of the built files. Go's mime
// package reads them from the Windows registry, which can map .js to
// text/plain; with nosniff the browser then refuses the script.
var assetTypes = map[string]string{
	".js":  "text/javascript; charset=utf-8",
	".css": "text/css; charset=utf-8",
	// the page's fonts, which the style sheet loads
	".woff2": "font/woff2",
}

// handleAssets serves the files under assets/. A folder gets 404, not
// the file list that http.FileServer would write.
func handleAssets() http.Handler {
	files := http.FileServerFS(page)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		// FileServer keeps a Content-Type that is already set
		if t, ok := assetTypes[path.Ext(r.URL.Path)]; ok {
			w.Header().Set("Content-Type", t)
		}
		files.ServeHTTP(w, r)
	})
}

// handlePage serves the page. It needs no secret: a tab without the key
// loads it and then asks for a fresh launch URL. The page has no inline
// script or style, so it works under the content security policy.
func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(page, "index.html")
	if err != nil {
		http.Error(w, "the page is not built", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}
