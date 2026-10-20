// Package webui serves the browser app: a complete Second Brain client
// that needs nothing installed on the device. It's plain HTML, CSS and
// JavaScript embedded in the server binary (no build step), and installs
// to a phone's home screen as a Progressive Web App.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed static
var files embed.FS

// Handler serves the app. Its files hold no data: everything personal
// comes from /api/ with the token, so they're public.
func Handler() http.Handler {
	sub, _ := fs.Sub(files, "static")
	fileServer := http.FileServerFS(sub)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob: data:; media-src 'self' blob:; "+
			"connect-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; frame-src 'self' blob:; "+
			"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(self), microphone=(self), geolocation=()")
		// The service worker keeps an offline copy; the network copy is
		// always revalidated so an upgraded server serves the new app.
		h.Set("Cache-Control", "no-cache")
		switch {
		case r.URL.Path == "/sw.js":
			h.Set("Service-Worker-Allowed", "/")
		case strings.HasSuffix(r.URL.Path, ".webmanifest"):
			h.Set("Content-Type", "application/manifest+json")
		}
		// Unknown paths get the app, which routes them itself; a missing
		// file (anything with an extension) is a plain 404.
		if r.URL.Path != "/" {
			if _, err := fs.Stat(sub, strings.TrimPrefix(r.URL.Path, "/")); err != nil {
				if path.Ext(r.URL.Path) != "" {
					http.NotFound(w, r)
					return
				}
				r.URL.Path = "/"
			}
		}
		fileServer.ServeHTTP(w, r)
	})
}
