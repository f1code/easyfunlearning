package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/f1code/easyfunlearning/internal/settings"
	"github.com/f1code/easyfunlearning/internal/store"
	"github.com/f1code/easyfunlearning/internal/web"
)

const (
	yesterday = "2026-12-28"
	today     = "2026-12-29"
	tomorrow  = "2026-12-30"
	token     = "s3cret"
)

type site struct {
	t   *testing.T
	st  *store.Store
	now time.Time
	env map[string]string

	stderr string // of the last efl call
}

// newSite starts a server and moves to an empty working directory.
func newSite(t *testing.T) *site {
	t.Helper()
	cfg, err := settings.FromEnv(func(k string) string {
		return map[string]string{"EFL_API_TOKEN": token,
			"EFL_ADMIN_HASH":  "pbkdf2-sha256:1:" + strings.Repeat("A", 22) + ":" + strings.Repeat("A", 43),
			"EFL_SESSION_KEY": strings.Repeat("k", 32), "EFL_CHECKINS": "09:30,13:00,16:00"}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	s := &site{t: t}
	if s.st, err = store.Open(filepath.Join(t.TempDir(), "efl.db")); err != nil {
		t.Fatal(err)
	}
	s.at("09:00")
	h := web.New(cfg, s.st, func() time.Time { return s.now })
	s.serve(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+token {
			t.Errorf("%s %s: Authorization %q", r.Method, r.URL, got)
		}
		h.ServeHTTP(w, r)
	})
	t.Chdir(t.TempDir())
	return s
}

func (s *site) serve(h http.HandlerFunc) {
	srv := httptest.NewServer(h)
	s.t.Cleanup(srv.Close)
	s.env = map[string]string{"EFL_URL": srv.URL, "EFL_API_TOKEN": token}
}

// at sets the clock to a Brussels time of today.
func (s *site) at(clock string) {
	s.t.Helper()
	v, err := time.Parse("2006-01-02 15:04 -07:00", today+" "+clock+" +01:00")
	if err != nil {
		s.t.Fatal(err)
	}
	s.now = v
}

// efl returns stdout followed by stderr.
func (s *site) efl(wantCode int, args ...string) string {
	s.t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(args, func(k string) string { return s.env[k] }, &stdout, &stderr)
	s.stderr = stderr.String()
	out := stdout.String() + s.stderr
	if code != wantCode {
		s.t.Errorf("efl %q: exit %d, want %d\n%s", args, code, wantCode, out)
	}
	if strings.Contains(out, token) {
		s.t.Errorf("efl %q prints the token:\n%s", args, out)
	}
	return out
}

func (s *site) wantOutput(got, want string) {
	s.t.Helper()
	if got != want {
		s.t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func (s *site) wantStored(date string, want ...string) {
	s.t.Helper()
	day, err := s.st.KidExercises(date)
	if err != nil {
		s.t.Fatal(err)
	}
	got := []string{}
	for _, e := range day {
		got = append(got, e.ID+":"+strings.TrimSpace(e.Body))
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		s.t.Errorf("stored on %s: %q, want %q", date, got, want)
	}
}

func (s *site) submit(id, answer string) {
	s.t.Helper()
	if err := s.st.AddSubmission(id, answer, s.now); err != nil {
		s.t.Fatal(err)
	}
}

func write(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeExercise(t *testing.T, date, id, checkin, body string) {
	t.Helper()
	write(t, "exercises/"+date+"/"+id+".md", fmt.Sprintf(
		"---\nid: %s\ntitle: T\nsubject: French\ncheckin: %q\nminutes: 15\n---\n%s\n", id, checkin, body))
}

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const serverLine = "server: 2026-12-29 09:00 Europe/Brussels; default check-ins 09:30, 13:00, 16:00; late after 60 min; missing after 19:00\n"

func TestCheck(t *testing.T) {
	s := newSite(t)
	s.wantOutput(s.efl(0, "check"), serverLine)
	s.wantOutput(s.efl(1, "check", today), serverLine+"no exercises in exercises/"+today+"\n")
	s.wantOutput(s.stderr, "")

	writeExercise(t, yesterday, "old", "08:00", "Q")
	writeExercise(t, today, "a", "09:30", "Q")
	write(t, "exercises/"+today+"/notes.txt", "ignored")
	writeExercise(t, tomorrow, "b", "13:00", "Q")
	writeExercise(t, tomorrow, "c", "14:15", "Q")
	s.wantOutput(s.efl(0, "check", today), serverLine+today+": 1 exercises ok\n")
	s.wantOutput(s.efl(0, "check"), serverLine+today+": 1 exercises ok\n"+tomorrow+": 2 exercises ok\n")

	writeExercise(t, today, "bad", "18:01", "Q")
	write(t, "exercises/"+today+"/typo.md",
		"---\nid: typo\ntitle: T\nsubject: F\ncheckin: 13:00\nminutes: 5\nnote: x\n---\nQ\n")
	s.wantOutput(s.efl(1, "check"), serverLine+
		"exercises/"+today+"/bad.md: checkin: \"18:01\" + late_after_minutes (60) falls after missing_after (19:00)\n"+
		"exercises/"+today+"/typo.md: note: unknown field\n"+
		tomorrow+": 2 exercises ok\n")
	s.wantOutput(s.stderr, "")

	write(t, "exercises/soon/a.md", "no front matter")
	s.wantOutput(s.efl(1, "check", "soon"), serverLine+
		"exercises/soon: date: \"soon\" is not a date in YYYY-MM-DD\n"+
		"exercises/soon/a.md: the first line must be ---\n")
}

func TestPublish(t *testing.T) {
	s := newSite(t)
	s.wantOutput(s.efl(1, "publish", today), "no exercises in exercises/"+today+"\n")

	writeExercise(t, today, "a", "13:00", "Qa")
	writeExercise(t, today, "b", "14:15", "Qb")
	s.wantOutput(s.efl(0, "publish", today), "created: a, b\n")
	s.wantStored(today, "a:Qa", "b:Qb")
	s.wantOutput(s.efl(0, "publish", today), "unchanged: a, b\n")

	writeExercise(t, today, "a", "13:00", "Qa2")
	if err := os.Remove("exercises/" + today + "/b.md"); err != nil {
		t.Fatal(err)
	}
	s.wantOutput(s.efl(0, "publish", today), "updated: a\non the server, missing in exercises/"+today+": b\n")
	s.wantStored(today, "a:Qa2", "b:Qb")
}

func TestPublishRefused(t *testing.T) {
	s := newSite(t)
	writeExercise(t, tomorrow, "a", "13:00", "Q")
	writeExercise(t, tomorrow, "bad", "18:01", "Q")
	s.wantOutput(s.efl(1, "publish", tomorrow), "exercises/"+tomorrow+
		"/bad.md: checkin: \"18:01\" + late_after_minutes (60) falls after missing_after (19:00)\nnothing published\n")
	s.wantOutput(s.stderr, "")
	s.wantStored(tomorrow)

	writeExercise(t, yesterday, "old", "13:00", "Q")
	s.wantOutput(s.efl(1, "publish", yesterday), "exercises/"+yesterday+
		": date: 2026-12-28 is before today, 2026-12-29\nnothing published\n")

	s.at("18:01")
	writeExercise(t, today, "late", "16:00", "Q")
	s.wantOutput(s.efl(1, "publish", today), "exercises/"+today+
		"/late.md: checkin: too late for today; use another day\nnothing published\n")
	s.wantStored(today)
}

func TestSubmittedStays(t *testing.T) {
	s := newSite(t)
	writeExercise(t, today, "a", "13:00", "Q")
	s.efl(0, "publish", today)
	s.submit("a", "answer")

	writeExercise(t, today, "a", "13:00", "Q2")
	if out := s.efl(1, "publish", today); !strings.Contains(out, "/a.md: id: ") {
		t.Errorf("publish: %s", out)
	}
	s.wantOutput(s.efl(1, "remove", "a"), "a has a submission and can't be removed\n")
	s.wantStored(today, "a:Q")
}

func TestRemove(t *testing.T) {
	s := newSite(t)
	writeExercise(t, today, "a", "13:00", "Q")
	s.efl(0, "publish", today)
	s.wantOutput(s.efl(0, "remove", "a"), "removed a\nexercises/"+today+
		"/a.md still exists: delete it, or the next publish of "+today+" creates the exercise again\n")
	s.wantStored(today)
	s.wantOutput(s.efl(1, "remove", "a"), "unknown exercise a\n")
	s.wantOutput(s.stderr, "unknown exercise a\n")
	s.wantOutput(s.efl(1, "remove", "x/../a?b"), "unknown exercise x/../a?b\n")
}

func TestPull(t *testing.T) {
	s := newSite(t)
	s.wantOutput(s.efl(0, "pull"), "no submissions\n")

	writeExercise(t, today, "a", "13:00", "Q")
	writeExercise(t, tomorrow, "b", "13:00", "Q")
	s.efl(0, "publish", today)
	s.efl(0, "publish", tomorrow)
	s.submit("a", "first")
	s.submit("a", "second")
	s.submit("b", "other")

	s.wantOutput(s.efl(0, "pull", "--since", tomorrow), "1 files in submissions/\n")
	if _, err := os.Stat("submissions/" + today); err == nil {
		t.Error("--since wrote an earlier day")
	}
	for range 2 {
		s.wantOutput(s.efl(0, "pull"), "3 files in submissions/\n")
	}
	if got := read(t, "submissions/"+today+"/a.md"); !strings.Contains(got, "version: 2\n") || !strings.HasSuffix(got, "\nsecond\n") {
		t.Errorf("latest version:\n%s", got)
	}
	if got := read(t, "submissions/"+today+"/a.v1.md"); !strings.HasSuffix(got, "\nfirst\n") {
		t.Errorf("first version:\n%s", got)
	}
	if out := s.efl(1, "pull", "--since", "soon"); !strings.Contains(out, "GET /api/submissions.zip?since=soon: 400") {
		t.Errorf("bad date: %s", out)
	}
}

func TestPullStaysInFolder(t *testing.T) {
	s := newSite(t)
	s.serve(func(w http.ResponseWriter, r *http.Request) {
		zw := zip.NewWriter(w)
		f, err := zw.Create("../x.md")
		if err != nil {
			t.Error(err)
		}
		f.Write([]byte("x"))
		zw.Close()
	})
	if out := s.efl(1, "pull"); !strings.Contains(out, `zip entry "../x.md": `) || !strings.Contains(out, "path escapes from parent") {
		t.Errorf("got %s", out)
	}
	if _, err := os.Stat("x.md"); err == nil {
		t.Error("pull wrote outside submissions/")
	}
}

func TestConfig(t *testing.T) {
	s := newSite(t)
	url := s.env["EFL_URL"]
	wantError := func(want string) {
		t.Helper()
		if out := s.efl(1, "check"); !strings.Contains(out, want) {
			t.Errorf("got %q, want %q in it", out, want)
		}
	}

	s.env = map[string]string{"EFL_URL": url}
	wantError("EFL_API_TOKEN")
	s.env = map[string]string{"EFL_API_TOKEN": token}
	wantError("EFL_URL")
	for _, bad := range []string{"http://example.com", "http://localhost.example.com", "example.com", "https://"} {
		s.env = map[string]string{"EFL_URL": bad, "EFL_API_TOKEN": token}
		wantError("EFL_URL must start with https://")
	}

	write(t, ".env", "# comment\n\nEFL_URL="+url+"/\nEFL_API_TOKEN="+token+"\n")
	s.env = nil
	s.efl(0, "check")
	write(t, ".env", "EFL_URL=http://example.com\nEFL_API_TOKEN=other\n")
	s.env = map[string]string{"EFL_URL": url, "EFL_API_TOKEN": token}
	s.efl(0, "check")
}

func TestOtherAnswers(t *testing.T) {
	s := newSite(t)
	s.serve(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no: "+r.Header.Get("Authorization"), 401)
	})
	s.wantOutput(s.efl(1, "pull"), "GET /api/submissions.zip: 401 Unauthorized\nno: Bearer ***\n")

	s.serve(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			t.Error("followed a redirect")
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	if out := s.efl(1, "pull"); !strings.Contains(out, "302 Found") {
		t.Errorf("redirect: %s", out)
	}

	closed := httptest.NewServer(nil)
	closed.Close()
	s.env["EFL_URL"] = closed.URL
	if out := s.efl(1, "pull"); !strings.HasPrefix(out, "GET /api/submissions.zip: ") || !strings.Contains(out, "connection refused") {
		t.Errorf("network error: %s", out)
	}
}

func TestWrongToken(t *testing.T) {
	cfg, err := settings.FromEnv(func(k string) string {
		return map[string]string{"EFL_API_TOKEN": "right",
			"EFL_ADMIN_HASH":  "pbkdf2-sha256:1:" + strings.Repeat("A", 22) + ":" + strings.Repeat("A", 43),
			"EFL_SESSION_KEY": strings.Repeat("k", 32)}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	s := newSite(t)
	s.serve(web.New(cfg, s.st, time.Now).ServeHTTP)
	if out := s.efl(1, "pull"); !strings.Contains(out, "401") {
		t.Errorf("got %s", out)
	}
}

func TestUsage(t *testing.T) {
	s := newSite(t)
	s.env = nil // usage comes before config
	for _, args := range [][]string{
		{}, {"status"}, {"check", today, tomorrow}, {"publish"}, {"remove"}, {"pull", today}, {"pull", "--until", today},
	} {
		s.efl(2, args...)
		if !strings.HasSuffix(s.stderr, usage) {
			t.Errorf("efl %q: stderr %q", args, s.stderr)
		}
	}
}
