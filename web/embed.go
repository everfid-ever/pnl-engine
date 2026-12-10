// Package web serves a credential-free shell; all account data comes from API.
package web

import (
	"embed"
	"net/http"
)

//go:embed index.html styles.css app.mjs model.mjs icon.svg
var files embed.FS

func Serve(w http.ResponseWriter, r *http.Request) bool {
	paths := map[string]string{"/": "index.html", "/styles.css": "styles.css", "/app.mjs": "app.mjs", "/model.mjs": "model.mjs", "/icon.svg": "icon.svg"}
	name, ok := paths[r.URL.Path]
	if !ok || (r.Method != "GET" && r.Method != "HEAD") {
		return false
	}
	if r.URL.RawQuery != "" {
		http.Error(w, "not found", http.StatusNotFound)
		return true
	}
	b, err := files.ReadFile(name)
	if err != nil {
		http.Error(w, "unavailable", 503)
		return true
	}
	types := map[string]string{"index.html": "text/html; charset=utf-8", "styles.css": "text/css; charset=utf-8", "app.mjs": "text/javascript; charset=utf-8", "model.mjs": "text/javascript; charset=utf-8", "icon.svg": "image/svg+xml"}
	w.Header().Set("Content-Type", types[name])
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	w.WriteHeader(200)
	if r.Method != "HEAD" {
		_, _ = w.Write(b)
	}
	return true
}
