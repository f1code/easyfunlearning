package web

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/f1code/easyfunlearning/internal/exercise"
	"github.com/f1code/easyfunlearning/internal/settings"
	"github.com/f1code/easyfunlearning/internal/store"
)

const (
	today    = "2026-12-29"
	tomorrow = "2026-12-30"
	sentinel = "SENTINEL-NOTES"
)

type site struct {
	t   *testing.T
	h   http.Handler
	st  *store.Store
	db  *sql.DB // for what no route shows
	now time.Time
}

func newSite(t *testing.T, now string) *site {
	t.Helper()
	cfg, err := settings.FromEnv(func(k string) string {
		return map[string]string{
			"EFL_API_TOKEN":   "s3cret",
			"EFL_ADMIN_HASH":  adminHash,
			"EFL_SESSION_KEY": sessionKey,
		}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "efl.db")
	s := &site{t: t}
	if s.st, err = store.Open(path); err != nil {
		t.Fatal(err)
	}
	if s.db, err = sql.Open("sqlite", path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.db.Close() })
	s.h = New(cfg, s.st, func() time.Time { return s.now })
	s.at(now)
	return s
}

// at sets the clock to Brussels winter time.
func (s *site) at(clock string) {
	s.t.Helper()
	v, err := time.Parse("2006-01-02 15:04 -07:00", clock+" +01:00")
	if err != nil {
		s.t.Fatal(err)
	}
	s.now = v.UTC()
}

func (s *site) do(method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer s3cret")
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	return w
}

func (s *site) publish(date string, files ...exercise.File) *httptest.ResponseRecorder {
	s.t.Helper()
	body, err := json.Marshal(map[string]any{"date": date, "files": files})
	if err != nil {
		s.t.Fatal(err)
	}
	return s.do("POST", "/api/publish", string(body))
}

func (s *site) wantPublished(w *httptest.ResponseRecorder, created, updated, unchanged, notInRequest string) {
	s.t.Helper()
	want := fmt.Sprintf(`{"created":[%s],"updated":[%s],"unchanged":[%s],"not_in_request":[%s]}`,
		created, updated, unchanged, notInRequest)
	if got := strings.TrimSpace(w.Body.String()); w.Code != 200 || got != want {
		s.t.Errorf("got %d %s\nwant 200 %s", w.Code, got, want)
	}
}

// wantProblems takes "file field" pairs.
func (s *site) wantProblems(w *httptest.ResponseRecorder, want ...string) {
	s.t.Helper()
	var body struct{ Problems []exercise.Problem }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		s.t.Fatalf("%d %s: %v", w.Code, w.Body, err)
	}
	var got []string
	for _, p := range body.Problems {
		got = append(got, p.File+" "+p.Field)
	}
	if w.Code != 422 || !slices.Equal(got, want) {
		s.t.Errorf("got %d %s, want problems %q", w.Code, w.Body, want)
	}
}

func (s *site) wantCode(w *httptest.ResponseRecorder, want int) {
	s.t.Helper()
	if w.Code != want {
		s.t.Errorf("got %d %s, want %d", w.Code, w.Body, want)
	}
}

func (s *site) submit(id, answer string) {
	s.t.Helper()
	if err := s.st.AddSubmission(id, answer, s.now); err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) query(q string) (v int64) {
	s.t.Helper()
	if err := s.db.QueryRow(q).Scan(&v); err != nil {
		s.t.Fatal(err)
	}
	return v
}

func file(id, checkin string) exercise.File {
	return exercise.File{Name: id + ".md", Content: fmt.Sprintf(
		"---\nid: %s\ntitle: \"T: %s\"\nsubject: French\ncheckin: %q\nminutes: 15\nparent_notes: %s\n---\nQuestion %s\n",
		id, id, checkin, sentinel, id)}
}

func edited(f exercise.File) exercise.File {
	f.Content += "One more line.\n"
	return f
}

func TestAuthoringNeedsToken(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("a", "13:00")), 200)
	for _, route := range []string{"POST /api/publish", "DELETE /api/exercises/a", "GET /api/submissions.zip"} {
		for _, auth := range []string{"", "Bearer", "Bearer wrong", "s3cret"} {
			method, path, _ := strings.Cut(route, " ")
			r := httptest.NewRequest(method, path, nil)
			if auth != "" {
				r.Header.Set("Authorization", auth)
			}
			w := httptest.NewRecorder()
			s.h.ServeHTTP(w, r)
			if w.Code != 401 {
				t.Errorf("%s with %q: %d", route, auth, w.Code)
			}
			if got := w.Header().Get("WWW-Authenticate"); got != "Bearer" {
				t.Errorf("%s with %q: WWW-Authenticate %q", route, auth, got)
			}
		}
	}
	if n := s.query("SELECT count(*) FROM exercises"); n != 1 {
		t.Errorf("%d exercises left, want 1", n)
	}
}

func TestPublishAgain(t *testing.T) {
	s := newSite(t, today+" 09:00")
	a, b := file("a", "13:00"), file("b", "16:00")
	s.wantPublished(s.publish(today, a, b), `"a","b"`, "", "", "")
	published := s.now.Unix()

	s.at(today + " 09:30")
	s.wantPublished(s.publish(today, a, b), "", "", `"a","b"`, "")
	if n := s.query("SELECT max(updated_at) FROM exercises"); n != published {
		t.Errorf("an unchanged exercise got updated_at %d, want %d", n, published)
	}

	s.wantPublished(s.publish(today, edited(a), b), "", `"a"`, `"b"`, "")
	if n := s.query("SELECT first_published_at FROM exercises WHERE id = 'a'"); n != published {
		t.Errorf("first published %d after an update, want %d", n, published)
	}
	if n := s.query("SELECT updated_at FROM exercises WHERE id = 'a' AND body LIKE '%One more line.%'"); n != s.now.Unix() {
		t.Errorf("updated at %d, want %d", n, s.now.Unix())
	}

	s.wantPublished(s.publish(today, b), "", "", `"b"`, `"a"`)
	if n := s.query("SELECT count(*) FROM exercises"); n != 2 {
		t.Errorf("%d exercises, want 2: publish must not delete", n)
	}
}

func TestPublishRefuses(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(tomorrow, file("taken", "13:00")), 200)

	s.wantProblems(s.publish(today, file("a", "13:00"), file("bad", "14:00"), file("taken", "13:00")),
		"bad.md checkin", "taken.md id")
	s.wantProblems(s.publish("2026-12-28", file("a", "13:00")), " date")
	s.wantProblems(s.publish("soon", file("a", "13:00")), " date")
	s.wantCode(s.do("POST", "/api/publish", `{"date":`), 400)
	s.wantCode(s.do("POST", "/api/publish", `{"date":"`+today+`","files":[]} x`), 400)
	big := file("a", "13:00")
	big.Content += strings.Repeat("x", 200<<10)
	s.wantCode(s.publish(today, big), 413)

	if n := s.query("SELECT count(*) FROM exercises"); n != 1 {
		t.Errorf("%d exercises, want only the first one", n)
	}
}

// A file with a problem of its own still gets the checks against stored data.
func TestPublishReportsEveryProblem(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("submitted", "13:00")), 200)
	s.wantCode(s.publish(tomorrow, file("taken", "13:00")), 200)
	s.submit("submitted", "answer")
	noMinutes := func(id, checkin string) exercise.File {
		f := file(id, checkin)
		f.Content = strings.Replace(f.Content, "minutes: 15", "minutes: 0", 1)
		return f
	}

	s.at(today + " 18:01")
	s.wantProblems(s.publish(today, noMinutes("taken", "13:00"), noMinutes("submitted", "13:00"),
		noMinutes("late", "16:00"), file("bad", "14:00")),
		"taken.md minutes", "submitted.md minutes", "late.md minutes", "bad.md checkin",
		"taken.md id", "submitted.md id", "late.md checkin")
}

func TestPublishSubmitted(t *testing.T) {
	s := newSite(t, today+" 09:00")
	a := file("a", "13:00")
	s.wantCode(s.publish(today, a), 200)
	s.submit("a", "answer")

	s.wantProblems(s.publish(today, edited(a), file("b", "13:00")), "a.md id")
	if n := s.query("SELECT count(*) FROM exercises"); n != 1 {
		t.Errorf("%d exercises, want 1", n)
	}
	s.wantPublished(s.publish(today, a), "", "", `"a"`, "")
	s.wantCode(s.do("DELETE", "/api/exercises/a", ""), 409)
}

func TestPublishTooLate(t *testing.T) {
	s := newSite(t, today+" 18:00")
	s.now = s.now.Add(999 * time.Millisecond)
	s.wantPublished(s.publish(today, file("a", "16:00")), `"a"`, "", "", "")

	s.at(today + " 18:01")
	s.wantProblems(s.publish(today, file("b", "16:00")), "b.md checkin")
	s.wantPublished(s.publish(today, edited(file("a", "16:00"))), "", `"a"`, "", "")
	s.wantPublished(s.publish(tomorrow, file("b", "16:00")), `"b"`, "", "", "")
}

func TestPublishAfterCheckin(t *testing.T) {
	s := newSite(t, today+" 11:30")
	s.wantCode(s.publish(today, file("a", "10:00")), 200)
	if n := s.query("SELECT first_published_at FROM exercises"); n != s.now.Unix() {
		t.Errorf("first published %d, want %d", n, s.now.Unix())
	}
}

func TestDelete(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("a", "13:00")), 200)
	if _, err := s.db.Exec("INSERT INTO events VALUES ('a', 'reminded', 1)"); err != nil {
		t.Fatal(err)
	}
	s.wantCode(s.do("DELETE", "/api/exercises/a", ""), 204)
	if n := s.query("SELECT (SELECT count(*) FROM exercises) + (SELECT count(*) FROM events)"); n != 0 {
		t.Errorf("%d rows left", n)
	}
	s.wantCode(s.do("DELETE", "/api/exercises/a", ""), 404)
}

func (s *site) unzip(w *httptest.ResponseRecorder) map[string]string {
	s.t.Helper()
	s.wantCode(w, 200)
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		s.t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			s.t.Fatal(err)
		}
		content, err := io.ReadAll(r)
		if err != nil {
			s.t.Fatal(err)
		}
		files[f.Name] = string(content)
	}
	return files
}

func TestSubmissionsZip(t *testing.T) {
	s := newSite(t, today+" 09:00")
	if got := s.unzip(s.do("GET", "/api/submissions.zip", "")); len(got) != 0 {
		t.Errorf("no submissions: got %v", got)
	}
	s.wantCode(s.publish(today, file("a", "10:00"), file("b", "10:00"), file("unanswered", "10:00")), 200)
	s.wantCode(s.publish(tomorrow, file("c", "10:00")), 200)
	s.at(today + " 10:59")
	s.submit("a", "first")
	s.at(today + " 11:00")
	s.submit("a", "second")
	s.submit("b", "only")
	s.at(tomorrow + " 09:00")
	s.submit("c", "next day")

	all := s.unzip(s.do("GET", "/api/submissions.zip", ""))
	names := slices.Sorted(maps.Keys(all))
	if !slices.Equal(names, []string{today + "/a.md", today + "/a.v1.md", today + "/b.md", tomorrow + "/c.md"}) {
		t.Errorf("entries: %q", names)
	}
	const latest = `---
id: a
title: 'T: a'
subject: French
checkin: "10:00"
version: 2
submitted_at: "2026-12-29T11:00:00+01:00"
status: on_time
---

## Question

Question a


## Answer

second
`
	if got := all[today+"/a.md"]; got != latest {
		t.Errorf("latest version:\n%s\nwant:\n%s", got, latest)
	}
	if got := all[today+"/a.v1.md"]; !strings.Contains(got, "version: 1\n") || !strings.HasSuffix(got, "\nfirst\n") {
		t.Errorf("first version:\n%s", got)
	}
	if got := all[today+"/b.md"]; !strings.Contains(got, "status: submitted_late\n") {
		t.Errorf("late submission:\n%s", got)
	}
	for name, content := range all {
		if strings.Contains(content, sentinel) {
			t.Errorf("%s holds parent_notes", name)
		}
	}

	since := slices.Collect(maps.Keys(s.unzip(s.do("GET", "/api/submissions.zip?since="+tomorrow, ""))))
	if !slices.Equal(since, []string{tomorrow + "/c.md"}) {
		t.Errorf("since %s: %q", tomorrow, since)
	}
	s.wantCode(s.do("GET", "/api/submissions.zip?since=yesterday", ""), 400)
}
