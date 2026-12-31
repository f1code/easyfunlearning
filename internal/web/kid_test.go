package web

import (
	"html"
	"maps"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func (s *site) answer(id, text string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/e/"+id, strings.NewReader(url.Values{"answer": {text}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	return w
}

// get returns the page's body and fails unless it answers 200 without parent notes.
func (s *site) get(path string) string {
	s.t.Helper()
	w := s.do("GET", path, "")
	s.wantCode(w, 200)
	if strings.Contains(w.Body.String(), sentinel) {
		s.t.Errorf("GET %s shows parent_notes", path)
	}
	return w.Body.String()
}

var (
	item = regexp.MustCompile(`(?s)<li .*?</li>`)
	tag  = regexp.MustCompile(`<[^>]*>`)
)

func text(fragment string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tag.ReplaceAllString(fragment, " "))), " ")
}

func (s *site) wantRows(want ...string) {
	s.t.Helper()
	s.wantRowsAt("/", want...)
}

func (s *site) wantRowsAt(path string, want ...string) {
	s.t.Helper()
	var got []string
	for _, row := range item.FindAllString(s.get(path), -1) {
		got = append(got, text(row))
	}
	if !slices.Equal(got, want) {
		s.t.Errorf("rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func (s *site) wantText(path, want string) {
	s.t.Helper()
	if got := text(s.get(path)); !strings.Contains(got, want) {
		s.t.Errorf("GET %s lacks %q:\n%s", path, want, got)
	}
}

func TestToday(t *testing.T) {
	s := newSite(t, today+" 00:00")
	if got := s.get("/"); !strings.Contains(got, "Nothing for today.") || strings.Contains(got, " done, about") {
		t.Errorf("empty day:\n%s", got)
	}
	s.wantCode(s.publish(today, file("b", "10:00"), file("a", "16:00"), file("c", "13:00"), file("d", "10:00")), 200)
	s.wantRows(
		"Due at 10:00 T: b French, 15 min Do it early",
		"Due at 10:00 T: d French, 15 min Do it early",
		"Due at 13:00 T: c French, 15 min Do it early",
		"Due at 16:00 T: a French, 15 min Do it early")

	// Submitted in the reverse of check-in order.
	s.at(today + " 09:10")
	s.wantCode(s.answer("a", "x"), 303)
	s.at(today + " 10:25")
	s.wantCode(s.answer("d", "x"), 303)
	s.at(today + " 13:05")
	s.wantRows(
		"Late T: b French, 15 min Start",
		"Due now T: c French, 15 min. Late after 14:00. Start",
		"Done T: d French, submitted at 10:25 See my answer",
		"Done T: a French, submitted at 09:10 See my answer")
	s.wantText("/", "Tuesday 29 December 2 of 4 done, about 30 minutes left 13:05")
	if !strings.Contains(s.get("/"), `<meta http-equiv="refresh" content="60; url=/">`) {
		t.Error("the page doesn't reload itself")
	}

	s.at(today + " 19:00")
	s.wantRows(
		"Late T: b French, 15 min Start",
		"Late T: c French, 15 min Start",
		"Done T: d French, submitted at 10:25 See my answer",
		"Done T: a French, submitted at 09:10 See my answer")
	s.wantCode(s.answer("b", "after missing_after"), 303)
}

// Work published after its check-in is due from then, so due order differs from check-in order.
func TestTodayPublishedAfterCheckin(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("noon", "13:00")), 200)
	s.at(today + " 13:30")
	s.wantCode(s.publish(today, file("morning", "10:00")), 200)
	s.wantRows(
		"Due now T: noon French, 15 min. Late after 14:00. Start",
		"Due now T: morning French, 15 min. Late after 14:30. Start")
}

func TestExerciseStatusLine(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("a", "13:00")), 200)
	for clock, want := range map[string]string{
		"12:59": "Due at 13:00", "13:00": "Due now, late after 14:00", "14:00": "Late", "19:00": "Late",
	} {
		s.at(today + " " + clock)
		s.wantText("/e/a", "Back to today T: a "+want+" Question a")
	}
	s.at(today + " 19:30")
	s.wantCode(s.answer("a", "x"), 303)
	s.wantText("/e/a", "Done, submitted at 19:30")
}

func TestFutureDaysAreUnknown(t *testing.T) {
	s := newSite(t, "2026-12-28 09:00")
	s.wantCode(s.publish("2026-12-28", file("yesterday", "10:00")), 200)
	s.wantCode(s.answer("yesterday", "x"), 303)
	s.wantCode(s.publish(tomorrow, file("tomorrow", "10:00")), 200)

	for _, clock := range []string{"00:00", "23:59"} {
		s.at(today + " " + clock)
		if got := s.get("/"); !strings.Contains(got, "Nothing for today.") || strings.Contains(got, "/e/") {
			t.Errorf("Today shows another day:\n%s", got)
		}
		s.wantCode(s.do("GET", "/?date="+tomorrow, ""), 404)
		unknown := s.do("GET", "/e/unknown", "")
		s.wantCode(unknown, 404)
		for _, id := range []string{"tomorrow", "unknown"} {
			for _, w := range []*httptest.ResponseRecorder{s.do("GET", "/e/"+id, ""), s.answer(id, "y"), s.answer(id, "")} {
				if w.Code != 404 || w.Body.String() != unknown.Body.String() {
					t.Errorf("%s: %d %s", id, w.Code, w.Body)
				}
			}
		}
	}
	if n := s.query("SELECT count(*) FROM submissions"); n != 1 {
		t.Errorf("%d submissions, want 1", n)
	}
}

func TestPastDay(t *testing.T) {
	const earlier = "2026-12-24"
	s := newSite(t, earlier+" 09:00")
	s.wantCode(s.publish(earlier, file("old", "10:00")), 200)
	s.wantCode(s.publish(yesterday, file("done", "10:00"), file("missed", "13:00")), 200)
	s.wantCode(s.publish(tomorrow, file("later", "10:00")), 200)
	s.at(yesterday + " 09:30")
	s.wantCode(s.answer("done", "x"), 303)

	s.at(today + " 09:00")
	s.wantRowsAt("/?date="+yesterday,
		"Late T: missed French, 15 min Start",
		"Done T: done French, submitted at 09:30 on 28 December See my answer")
	got := s.get("/?date=" + yesterday)
	s.wantContains(text(got), "Monday 28 December 1 of 2 done Previous day Today Late")
	for _, unwanted := range []string{"minutes left", "http-equiv", "Finish something early", "reminder.zip", "09:00", tomorrow} {
		if strings.Contains(got, unwanted) {
			t.Errorf("past day shows %q:\n%s", unwanted, got)
		}
	}
	s.wantContains(s.get("/e/missed"), `href="/?date=`+yesterday+`">Back to Monday 28 December</a>`)

	links := regexp.MustCompile(`href="(/\?date=[^"]*|/)"`)
	for path, want := range map[string]string{
		"/":                   "/?date=" + yesterday,
		"/?date=" + today:     "/?date=" + yesterday,
		"/?date=" + yesterday: "/?date=" + earlier + " /",
		"/?date=2026-12-26":   "/?date=" + earlier + " /?date=" + yesterday + " /",
		"/?date=" + earlier:   "/?date=" + yesterday + " /",
	} {
		var hrefs []string
		for _, m := range links.FindAllStringSubmatch(s.get(path), -1) {
			hrefs = append(hrefs, m[1])
		}
		if got := strings.Join(hrefs, " "); got != want {
			t.Errorf("GET %s links to %q, want %q", path, got, want)
		}
	}
	s.wantText("/?date=2026-12-26", "Nothing for this day.")
	s.wantCode(s.do("GET", "/?date=2026-12-32", ""), 400)
}

func TestAnswerPastWork(t *testing.T) {
	s := newSite(t, yesterday+" 09:00")
	s.wantCode(s.publish(yesterday, file("done", "10:00"), file("missed", "13:00")), 200)
	s.wantCode(s.answer("done", "x"), 303)
	s.at(today + " 09:00")
	s.wantCode(s.publish(today, file("new", "10:00")), 200)
	s.wantRows("Due at 10:00 T: new French, 15 min Do it early")

	s.wantCode(s.answer("missed", "y"), 303)
	s.wantCode(s.answer("done", "better"), 303)
	s.wantTable("/admin?date="+yesterday,
		"10:00 T: done French, 15 min None 0 09:00 last 09:00 on 29 December On time",
		"13:00 T: missed French, 15 min None 0 09:00 on 29 December Late")
	s.wantContains(s.get("/e/done"), ">\nbetter</textarea>", "Version 1, submitted at 09:00 on 28 December")
	s.wantText("/", "0 of 1 done, about 15 minutes left")
	s.wantStatuses("new not_due")
	s.wantRows(
		"Due at 10:00 T: new French, 15 min Do it early",
		"Done T: done French, submitted at 09:00 See my answer",
		"Done T: missed French, submitted at 09:00 See my answer")
	s.at(tomorrow + " 00:00")
	s.wantRows()
}

func TestSubmit(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("a", "10:00")), 200)

	for _, blank := range []string{"", " \r\n\t"} {
		w := s.answer("a", blank)
		s.wantCode(w, 422)
		if !strings.Contains(w.Body.String(), "Write an answer first") || strings.Contains(w.Body.String(), sentinel) {
			t.Errorf("blank answer:\n%s", w.Body)
		}
	}
	s.wantCode(s.answer("a", strings.Repeat("x", 200<<10)), 413)
	if n := s.query("SELECT count(*) FROM submissions"); n != 0 {
		t.Fatalf("%d submissions, want 0", n)
	}

	s.at(today + " 10:25")
	w := s.answer("a", "\r\nfirst\r\n<script>alert(1)</script>")
	if s.wantCode(w, 303); w.Header().Get("Location") != "/e/a" {
		t.Errorf("redirect to %q", w.Header().Get("Location"))
	}
	if n := s.query("SELECT count(*) FROM submissions WHERE answer = char(10) || 'first' || char(10) || '<script>alert(1)</script>'"); n != 1 {
		t.Error("the answer isn't stored with \\n")
	}
	// The browser drops the first of the two newlines.
	if got := s.get("/e/a"); !strings.Contains(got, ">\n\nfirst\n&lt;script&gt;alert(1)&lt;/script&gt;</textarea>") {
		t.Errorf("first answer:\n%s", got)
	}
	s.wantCode(s.answer("a", "\r\nfirst\r\n<script>alert(1)</script>"), 303)
	if n := s.query("SELECT count(*) FROM submissions"); n != 1 {
		t.Errorf("%d versions after the same answer twice, want 1", n)
	}

	w = s.answer("a", "")
	s.wantCode(w, 422)
	for _, want := range []string{"Write an answer first", "Submitted. You can still change it and submit again."} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("blank answer after a submission lacks %q:\n%s", want, w.Body)
		}
	}

	s.at(today + " 11:01")
	s.wantCode(s.answer("a", "second"), 303)
	got := s.get("/e/a")
	for _, want := range []string{
		">\nsecond</textarea>", "Submit again", "Submitted. You can still change it and submit again.",
		"<summary>Version 1, submitted at 10:25</summary>", "&lt;script&gt;alert(1)&lt;/script&gt;</p>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("exercise page lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "<script>") || strings.Contains(got, "Version 2") {
		t.Errorf("exercise page:\n%s", got)
	}
	s.wantRows("Done T: a French, submitted at 11:01 See my answer")
	s.wantText("/e/a", "Done, submitted at 11:01")
	s.wantStatuses("a on_time") // the first submission decides
}

func TestPreview(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("a", "10:00")), 200)
	w := s.do("POST", "/preview", "| a |\n|---|\n| $x^2$ |\n\n<script>alert(1)</script>")
	s.wantCode(w, 200)
	got := w.Body.String()
	for _, want := range []string{"<table>", `<span class="math inline">x^2</span>`, "&lt;script&gt;"} {
		if !strings.Contains(got, want) {
			t.Errorf("preview lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, sentinel) || w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("preview: %v\n%s", w.Header(), got)
	}
	s.wantCode(s.do("POST", "/preview", strings.Repeat("x", 200<<10+1)), 413)
}

func TestLocalFilesOnly(t *testing.T) {
	s := newSite(t, today+" 10:00")
	s.wantCode(s.publish(today, file("a", "10:00")), 200)
	otherHost := regexp.MustCompile(`(?i)https?:|["'(]//|@import`)
	for _, path := range []string{"/", "/e/a", "/static/app.css"} {
		if got := otherHost.FindString(s.get(path)); got != "" {
			t.Errorf("GET %s names another host: %q", path, got)
		}
	}
	for _, path := range []string{
		"/static/app.js", "/static/preview.js", "/static/math.js", "/static/katex/katex.min.js", "/static/katex/katex.min.css",
		"/static/katex/fonts/KaTeX_Main-Regular.woff2", "/static/fonts/schibsted-grotesk-latin-wght-normal.woff2",
	} {
		s.wantCode(s.do("GET", path, ""), 200)
	}
}

func TestStaticServesNoTemplates(t *testing.T) {
	s := newSite(t, today+" 10:00")
	s.wantCode(s.do("GET", "/static/%2e%2e/templates/today.html", ""), 404)
}

func TestReminderZip(t *testing.T) {
	s := newSite(t, today+" 10:00")
	const link = `href="/reminder.zip">Install the reminder</a>`
	s.wantContains(s.get("/"), link)
	s.wantCode(s.publish(today, file("a", "10:00")), 200)
	s.wantContains(s.get("/"), link)

	w := s.do("GET", "/reminder.zip", "")
	s.wantAttachment(w, "application/zip", "easyfunlearning-reminder.zip")
	files := s.unzip(w)
	const folder = "easyfunlearning-reminder/"
	want := []string{folder + "README.txt", folder + "install.py", folder + "logic.py", folder + "reminder.py"}
	if names := slices.Sorted(maps.Keys(files)); !slices.Equal(names, want) {
		t.Errorf("zip: %q, want %q", names, want)
	}
	s.wantContains(files[folder+"README.txt"], "python install.py")
}
