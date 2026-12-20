package webui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestUnifiedHTTPEntry(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("GameLink UI"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "assets", "main.js"), []byte("console.log('gamelink')"), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(418) }), root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path string
		code         int
	}{{"GET", "/", 200}, {"GET", "/rooms/example", 200}, {"GET", "/assets/main.js", 200}, {"GET", "/assets/missing.js", 404}, {"GET", "/.env", 404}, {"GET", "/api/v1/games", 418}, {"GET", "/api/v1/missing", 418}, {"GET", "/health/ready", 418}, {"POST", "/", 405}} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.code {
				t.Fatalf("got %d want %d", w.Code, tc.code)
			}
			if tc.path == "/assets/main.js" && w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
				t.Fatal("missing cache control")
			}
		})
	}
	if _, err := Handler(http.NotFoundHandler(), t.TempDir()); err == nil {
		t.Fatal("accepted missing frontend")
	}
}
