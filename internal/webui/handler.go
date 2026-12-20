// Package webui serves React alongside the HTTP and WebSocket API.
package webui

import (
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func Handler(api http.Handler, root string) (http.Handler, error) {
	info, err := os.Stat(filepath.Join(root, "index.html"))
	if err != nil || info.IsDir() {
		return nil, fmt.Errorf("frontend index.html not found in %s", root)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/health" || strings.HasPrefix(r.URL.Path, "/health/") {
			api.ServeHTTP(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self' ws: wss:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", 405)
			return
		}
		rel := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		for _, part := range strings.Split(rel, "/") {
			if strings.HasPrefix(part, ".") || strings.Contains(part, "\\") {
				http.NotFound(w, r)
				return
			}
		}
		if rel == "" {
			rel = "index.html"
		}
		file := filepath.Join(root, filepath.FromSlash(rel))
		stat, statErr := os.Stat(file)
		if statErr != nil || stat.IsDir() {
			if filepath.Ext(rel) != "" || strings.HasPrefix(rel, "assets/") || strings.HasPrefix(rel, "licenses/") {
				http.NotFound(w, r)
				return
			}
			file = filepath.Join(root, "index.html")
		}
		if strings.HasPrefix(rel, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		http.ServeFile(w, r, file)
	}), nil
}
