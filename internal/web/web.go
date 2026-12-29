// Package web serves the site's pages and API.
package web

import (
	"io"
	"net/http"
	"time"

	"github.com/f1code/easyfunlearning/internal/settings"
	"github.com/f1code/easyfunlearning/internal/store"
)

const maxBody = 200 << 10

// KaTeX sets inline styles. The rest is a second guard behind the Markdown
// renderer's escaping, and stops remote images in answers.
const csp = "default-src 'self'; style-src 'self' 'unsafe-inline'"

// New returns the site. Handlers read the time only through now.
func New(cfg settings.Settings, st *store.Store, now func() time.Time) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "easyfunlearning\n")
	})
	authoringRoutes(mux, cfg, st, now)
	limited := http.MaxBytesHandler(mux, maxBody)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", csp)
		limited.ServeHTTP(w, r)
	})
}
