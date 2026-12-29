package web

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/f1code/easyfunlearning/internal/settings"
)

func TestStatusAndCSP(t *testing.T) {
	h := New(settings.Settings{}, nil, time.Now)
	for path, want := range map[string]int{"/": 200, "/nope": 404} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Errorf("GET %s: %d, want %d", path, w.Code, want)
		}
		if got := w.Header().Get("Content-Security-Policy"); got != "default-src 'self'; style-src 'self' 'unsafe-inline'" {
			t.Errorf("GET %s: CSP %q", path, got)
		}
	}
}
