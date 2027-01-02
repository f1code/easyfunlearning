package web

import (
	"html"
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func (s *site) adminGet(path string) *httptest.ResponseRecorder {
	return s.withSession("GET", path, newSession(sessionKey, s.now.Add(time.Hour)))
}

func (s *site) wantAttachment(w *httptest.ResponseRecorder, contentType, name string) {
	s.t.Helper()
	s.wantCode(w, 200)
	if got := w.Header().Get("Content-Type"); got != contentType {
		s.t.Errorf("Content-Type %q, want %q", got, contentType)
	}
	if got, want := w.Header().Get("Content-Disposition"), `attachment; filename="`+name+`"`; got != want {
		s.t.Errorf("Content-Disposition %q, want %q", got, want)
	}
}

func (s *site) wantContains(body string, want ...string) {
	s.t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			s.t.Errorf("lacks %q:\n%s", w, body)
		}
	}
}

func TestSubmissionNeedsSession(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("a", "10:00")), 200)
	s.submit("a", "x")
	for _, path := range []string{"/admin/e/a", "/admin/e/a/download", "/admin/submissions.zip"} {
		w := s.do("GET", path, "")
		s.wantRedirect(w, "/admin/login")
		if strings.Contains(w.Body.String(), sentinel) {
			t.Errorf("GET %s shows parent_notes", path)
		}
	}
}

func TestSubmissionPage(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("a", "10:00")), 200)
	s.at(today + " 10:25")
	s.submit("a", "**one**")
	s.at(today + " 11:30")
	s.submit("a", "**two**")
	s.at(today + " 11:40")
	s.submit("a", "\n**three** $x^2$")

	s.at(tomorrow + " 09:00")
	got := s.admin("/admin/e/a")
	s.wantContains(got, `href="/admin?date=`+today+`"`, `href="/admin/e/a/download"`,
		"<strong>three</strong>", `<span class="math inline">x^2</span>`, "<pre class=\"raw\">\n\n**three** $x^2$</pre>",
		"<strong>two</strong>", "<pre class=\"raw\">\n**two**</pre>", "<strong>one</strong>", "<pre class=\"raw\">\n**one**</pre>")
	s.wantContains(text(got),
		"T: a French, Tuesday 29 December 2026, check-in 10:00 On time Download .md Answer three x^2 Raw Markdown",
		"Your notes, hidden from your kid "+sentinel+" Question Question a Version 2, submitted at 11:30 two",
		"Version 1, submitted at 10:25 one")
	if strings.Contains(got, "Version 3") || strings.Contains(got, "Not submitted") {
		t.Errorf("submission page:\n%s", got)
	}
}

func TestPagesLoadScripts(t *testing.T) {
	const assets = `<link rel="stylesheet" href="/static/katex/katex.min.css">
<script defer src="/static/katex/katex.min.js"></script>
<script defer src="/static/math.js"></script>`
	s := newSite(t, today+" 10:00")
	s.wantCode(s.publish(today, file("a", "10:00")), 200)
	const preview = `<script defer src="/static/preview.js"></script>`
	s.wantContains(s.get("/e/a"), assets+"\n<script defer src=\"/static/app.js\"></script>\n"+preview)
	got := s.admin("/admin/e/a")
	s.wantContains(got, assets)
	if strings.Contains(got, preview) {
		t.Error("the preview script loads without a comment form")
	}
	s.submit("a", "one")
	s.wantContains(s.admin("/admin/e/a"), assets+"\n"+preview, `id="toggle"`, `id="preview"`)
}

func TestSubmissionPageEscapes(t *testing.T) {
	const script = "<script>alert(1)</script>"
	s := newSite(t, today+" 09:00")
	a := file("a", "10:00")
	a.Content = strings.Replace(a.Content, sentinel, "NOTE "+script, 1)
	s.wantCode(s.publish(today, a), 200)
	for _, answer := range []string{script, "$" + script + "$", "$$" + script + "$$"} {
		s.submit("a", answer)
		got := s.admin("/admin/e/a")
		if strings.Contains(got, "<script>alert") {
			t.Errorf("answer %s runs:\n%s", answer, got)
		}
		page, _, _ := strings.Cut(got, "Your notes")
		if n := strings.Count(html.UnescapeString(page), script); n != 2 {
			t.Errorf("answer %s: shown %d times, want rendered and raw:\n%s", answer, n, page)
		}
		s.wantContains(text(got), "hidden from your kid NOTE "+script)
	}
}

func TestSubmissionPageWithoutSubmission(t *testing.T) {
	s := newSite(t, today+" 09:00")
	b := file("b", "10:00")
	b.Content = strings.Replace(b.Content, "parent_notes: "+sentinel+"\n", "", 1)
	s.wantCode(s.publish(today, file("a", "10:00"), b), 200)
	got := s.admin("/admin/e/a")
	s.wantContains(text(got), "Not due yet Answer Not submitted. Your notes, hidden from your kid "+sentinel+" Question Question a")
	if strings.Contains(got, "ownload") {
		t.Errorf("download link without a submission:\n%s", got)
	}
	if got := s.admin("/admin/e/b"); strings.Contains(got, "Your notes") {
		t.Errorf("empty notes show:\n%s", got)
	}
	s.wantCode(s.adminGet("/admin/e/a/download"), 404)
	s.wantCode(s.adminGet("/admin/e/unknown"), 404)
	s.wantCode(s.adminGet("/admin/e/unknown/download"), 404)
}

func TestAdminDownloads(t *testing.T) {
	const dayZip = "/admin/submissions.zip?date=" + today
	s := newSite(t, today+" 09:00")
	if got := s.unzip(s.adminGet(dayZip)); len(got) != 0 {
		t.Errorf("nothing submitted: %v", got)
	}
	s.wantCode(s.publish(today, file("a", "10:00"), file("b", "10:00")), 200)
	s.wantCode(s.publish(tomorrow, file("c", "10:00")), 200)
	s.submit("a", "first")
	s.at(today + " 11:30") // late, but version 1 keeps the status
	s.submit("a", "second")
	s.submit("b", "only")
	s.at(tomorrow + " 09:00")
	s.submit("c", "next day")

	w := s.adminGet(dayZip)
	s.wantAttachment(w, "application/zip", "submissions-"+today+".zip")
	day := s.unzip(w)
	if names := slices.Sorted(maps.Keys(day)); !slices.Equal(names, []string{today + "/a.md", today + "/a.v1.md", today + "/b.md"}) {
		t.Errorf("day zip: %q", names)
	}
	s.wantContains(day[today+"/a.md"], "version: 2\n", "status: on_time\n", "\nsecond\n")

	for _, id := range []string{"a", "b"} {
		w = s.adminGet("/admin/e/" + id + "/download")
		s.wantAttachment(w, "text/markdown; charset=utf-8", id+".md")
		if got, want := w.Body.String(), day[today+"/"+id+".md"]; got != want {
			t.Errorf("download:\n%s\nwant the zip's entry:\n%s", got, want)
		}
	}

	w = s.adminGet("/admin/submissions.zip")
	s.wantAttachment(w, "application/zip", "submissions.zip")
	all := s.unzip(w)
	if names := slices.Sorted(maps.Keys(all)); !slices.Equal(names,
		[]string{today + "/a.md", today + "/a.v1.md", today + "/b.md", tomorrow + "/c.md"}) {
		t.Errorf("full zip: %q", names)
	}
	for name, content := range all {
		if strings.Contains(content, sentinel) {
			t.Errorf("%s holds parent_notes", name)
		}
	}
	for _, date := range []string{"nonsense", "", "2026-02-30"} {
		s.wantCode(s.adminGet("/admin/submissions.zip?date="+date), 400)
	}
}

func TestDayLinks(t *testing.T) {
	const downloadDay = `href="/admin/submissions.zip?date=` + today + `">Download the day</a>`
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("a", "10:00")), 200)
	got := s.admin("/admin")
	s.wantContains(got, `<a href="/admin/e/a">T: a</a>`, `href="/admin/submissions.zip">Download everything</a>`)
	if strings.Contains(got, "Download the day") {
		t.Errorf("day download without a submission:\n%s", got)
	}
	s.submit("a", "x")
	s.wantContains(s.admin("/admin"), downloadDay)
}
