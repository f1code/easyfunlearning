package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	adminPassword = "open sesame"
	adminHash     = "pbkdf2-sha256:1:MDEyMzQ1Njc4OWFiY2RlZg:zF8Lb8N9CQYT9OPGzNkHu-XtJdWfBOz071v-ahFC-ZA" // 1 round: fast
	sessionKey    = "0123456789abcdef0123456789abcdef"
)

func (s *site) login(pw string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/admin/login", strings.NewReader(url.Values{"password": {pw}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	return w
}

func (s *site) withSession(method, path, value string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.AddCookie(&http.Cookie{Name: "efl_session", Value: value})
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	return w
}

func (s *site) wantRedirect(w *httptest.ResponseRecorder, to string) {
	s.t.Helper()
	if got := w.Header().Get("Location"); w.Code != 303 || got != to {
		s.t.Errorf("got %d to %q, want 303 to %s", w.Code, got, to)
	}
}

// wantRefused checks that even the right password is refused.
func (s *site) wantRefused(seconds int) {
	s.t.Helper()
	w := s.login(adminPassword)
	n := strconv.Itoa(seconds)
	if got := w.Header().Get("Retry-After"); w.Code != 429 || got != n ||
		!strings.Contains(w.Body.String(), "Too many wrong passwords. Try again in "+n+" seconds.") ||
		strings.Contains(w.Body.String(), "aria-invalid") {
		s.t.Errorf("got %d, Retry-After %q, want 429 and %s:\n%s", w.Code, got, n, w.Body)
	}
}

func (s *site) wantWrong() {
	s.t.Helper()
	w := s.login("wrong")
	if w.Code != 401 || !strings.Contains(w.Body.String(), "Wrong password.") ||
		!strings.Contains(w.Body.String(), "aria-invalid") || len(w.Result().Cookies()) > 0 {
		s.t.Errorf("got %d, cookies %v:\n%s", w.Code, w.Result().Cookies(), w.Body)
	}
}

func TestAdminSession(t *testing.T) {
	s := newSite(t, today+" 20:00")
	s.wantRedirect(s.do("GET", "/admin", ""), "/admin/login")
	s.wantRedirect(s.do("POST", "/admin/logout", ""), "/admin/login")
	if w := s.do("GET", "/admin/login", ""); w.Code != 200 || w.Header().Get("Content-Security-Policy") != csp ||
		strings.Contains(w.Body.String(), "problem") {
		t.Errorf("login page: %d %v\n%s", w.Code, w.Header(), w.Body)
	}

	w := s.login(adminPassword)
	s.wantRedirect(w, "/admin")
	value, attributes, _ := strings.Cut(w.Header().Get("Set-Cookie"), "; ")
	value = strings.TrimPrefix(value, "efl_session=")
	if want := "Path=/admin; Max-Age=2592000; HttpOnly; Secure; SameSite=Lax"; attributes != want {
		t.Errorf("cookie attributes %q, want %q", attributes, want)
	}
	if w := s.withSession("GET", "/admin", value); w.Code != 200 || !strings.Contains(w.Body.String(), "Log out") {
		t.Errorf("admin page: %d\n%s", w.Code, w.Body)
	}

	exp, sig, _ := strings.Cut(value, ".")
	expiry := s.now.Add(30 * 24 * time.Hour)
	if exp != strconv.FormatInt(expiry.Unix(), 10) {
		t.Errorf("expiry %s, want %d", exp, expiry.Unix())
	}
	for name, bad := range map[string]string{
		"empty":             "",
		"no signature":      exp,
		"changed expiry":    strconv.FormatInt(expiry.Unix()+1, 10) + "." + sig,
		"changed signature": exp + "." + strings.Repeat("A", len(sig)),
		"another key":       newSession(strings.Repeat("x", 32), expiry),
	} {
		t.Run(name, func(t *testing.T) {
			s.wantRedirect(s.withSession("GET", "/admin", bad), "/admin/login")
		})
	}

	w = s.withSession("POST", "/admin/logout", value)
	s.wantRedirect(w, "/admin/login")
	if got, want := w.Header().Get("Set-Cookie"), "efl_session=; Path=/admin; Max-Age=0; HttpOnly; Secure; SameSite=Lax"; got != want {
		t.Errorf("logout cookie %q, want %q", got, want)
	}

	s.now = expiry.Add(-time.Second)
	s.wantCode(s.withSession("GET", "/admin", value), 200)
	s.now = expiry
	s.wantRedirect(s.withSession("GET", "/admin", value), "/admin/login")
}

func TestAdminLoginSlowDown(t *testing.T) {
	s := newSite(t, today+" 20:00")
	s.wantWrong()
	s.wantRefused(1)
	s.now = s.now.Add(time.Second)
	s.wantRedirect(s.login(adminPassword), "/admin")

	for _, seconds := range []int{1, 2, 4, 8, 16, 32, 60, 60} {
		s.wantWrong()
		s.wantRefused(seconds)
		s.now = s.now.Add(time.Duration(seconds)*time.Second - time.Millisecond)
		s.wantRefused(1)
		s.now = s.now.Add(time.Millisecond)
	}
	s.wantRedirect(s.login(adminPassword), "/admin")
	s.wantWrong()
	s.wantRefused(1)
}

func TestAdminLoginTooLarge(t *testing.T) {
	s := newSite(t, today+" 20:00")
	s.wantCode(s.login(strings.Repeat("x", maxBody+1)), 413)
	s.wantRedirect(s.login(adminPassword), "/admin") // it didn't count as a wrong password
}

func TestAdminLoginParallel(t *testing.T) {
	s := newSite(t, today+" 20:00")
	codes := make(chan int)
	for range 20 {
		go func() { codes <- s.login("wrong").Code }()
	}
	count := map[int]int{}
	for range 20 {
		count[<-codes]++
	}
	if count[401] != 1 || count[429] != 19 {
		t.Errorf("got %v, want one 401 and 19 times 429", count)
	}
}
