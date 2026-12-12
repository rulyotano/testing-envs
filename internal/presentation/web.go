package presentation

import (
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// WithWeb serves the built web app from dir, and everything under /api from api.
// Paths that are not files get index.html, so the app's own routes work on reload.
func WithWeb(api http.Handler, dir fs.FS) http.Handler {
	files := http.FileServerFS(dir)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			api.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if info, err := fs.Stat(dir, name); name == "" || errors.Is(err, fs.ErrNotExist) || (err == nil && info.IsDir()) {
			// The app's routes, and index.html itself: always check for a new version.
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFileFS(w, r, dir, "index.html")
			return
		}
		if strings.HasPrefix(name, "assets/") {
			// Vite puts a content hash in these names.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		files.ServeHTTP(w, r)
	})
}
