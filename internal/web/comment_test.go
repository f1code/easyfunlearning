package web

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func (s *site) comment(id string, version int, kind, text string) *httptest.ResponseRecorder {
	return s.commentForm(id, url.Values{"version": {strconv.Itoa(version)}, "kind": {kind}, "text": {text}})
}

func (s *site) commentForm(id string, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/admin/e/"+id+"/comment", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: newSession(sessionKey, s.now.Add(time.Hour))})
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	return w
}

// wantComments takes "id kind" pairs in the order of the response.
func (s *site) wantComments(want ...string) {
	s.t.Helper()
	var body struct {
		Comments []struct {
			ID   string `json:"exercise_id"`
			Kind string
		}
	}
	if err := json.Unmarshal([]byte(s.get("/api/today")), &body); err != nil {
		s.t.Fatal(err)
	}
	var got []string
	for _, c := range body.Comments {
		got = append(got, c.ID+" "+c.Kind)
	}
	if !slices.Equal(got, want) {
		s.t.Errorf("comments %q, want %q", got, want)
	}
}

func TestCommentSameDay(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("a", "10:00"), file("b", "10:00"), file("c", "13:00"), file("d", "16:00")), 200)
	s.wantCode(s.answer("a", "x"), 303)
	s.wantCode(s.answer("b", "x"), 303)
	s.at(today + " 13:05")
	s.wantRedirect(s.comment("a", 1, "nice", ""), "/admin?date="+today)
	s.wantRedirect(s.comment("b", 1, "again", "See $x^2$\r\nand **2**"), "/admin?date="+today)

	s.wantRows(
		"Due now T: c French, 15 min. Late after 14:00. Start",
		"Take another look T: b French, submitted at 09:00 Read the comment",
		"Due at 16:00 T: d French, 15 min Do it early",
		"Done T: a French, submitted at 09:00 Nice work Read the comment")
	s.wantText("/", "2 of 4 done, about 30 minutes left")
	s.wantComments("a nice", "b again")
	s.wantTable("/admin",
		"10:00 T: a French, 15 min None 0 09:00 On time Nice work",
		"10:00 T: b French, 15 min None 0 09:00 On time Take another look",
		"13:00 T: c French, 15 min None 0 Not yet Due now",
		"16:00 T: d French, 15 min None 0 Not yet Not due yet")

	s.wantText("/e/a", "Done, submitted at 09:00 Nice work Question a")
	s.wantText("/e/b", "Done, submitted at 09:00 Take another look See x^2 and 2 Change your answer and submit again. Question b")
	s.wantContains(s.get("/e/b"), `<span class="math inline">x^2</span>`, "<strong>2</strong>")
	s.wantComments("b again") // opening ends "nice" only
	s.wantRows(
		"Due now T: c French, 15 min. Late after 14:00. Start",
		"Take another look T: b French, submitted at 09:00 Read the comment",
		"Due at 16:00 T: d French, 15 min Do it early",
		"Done T: a French, submitted at 09:00 Nice work Read the comment")

	// Editing counts as new.
	s.wantCode(s.comment("a", 1, "nice", "edited"), 303)
	s.wantComments("a nice", "b again")

	s.wantCode(s.answer("b", "x"), 303) // the same answer adds no version
	s.wantComments("a nice", "b again")
	s.at(today + " 13:30")
	s.wantCode(s.answer("b", "y"), 303)
	s.wantComments("a nice")
	s.wantRows(
		"Due now T: c French, 15 min. Late after 14:00. Start",
		"Due at 16:00 T: d French, 15 min Do it early",
		"Done T: a French, submitted at 09:00 Nice work Read the comment",
		"Done T: b French, submitted at 13:30 See my answer")
	got := text(s.get("/e/b"))
	if strings.Contains(got, "Change your answer") {
		t.Errorf("a new answer keeps the request:\n%s", got)
	}
	s.wantContains(got, "Version 1, submitted at 09:00 x Take another look See x^2 and 2")
	s.wantContains(text(s.admin("/admin/e/b")), "Version 1, submitted at 09:00 x Raw Markdown x Take another look See x^2 and 2")
	s.wantStatuses("a on_time", "b on_time", "c due_now", "d not_due")

	s.wantCode(s.comment("a", 1, "remove", ""), 303)
	s.wantCode(s.comment("a", 1, "remove", ""), 303)
	s.wantComments()
}

func TestCommentOnEarlierWork(t *testing.T) {
	s := newSite(t, yesterday+" 09:00")
	s.wantCode(s.publish(yesterday, file("again", "10:00"), file("nice", "13:00"), file("plain", "16:00")), 200)
	for _, id := range []string{"again", "nice", "plain"} {
		s.wantCode(s.answer(id, "x"), 303)
	}
	s.at(yesterday + " 20:00")
	s.wantCode(s.comment("again", 1, "again", "look"), 303)
	s.wantCode(s.comment("nice", 1, "nice", "good"), 303)

	s.at(today + " 00:00")
	againRow := "Take another look T: again French, submitted at 09:00 on 28 December Read the comment"
	niceRow := "Done T: nice French, submitted at 09:00 on 28 December Nice work Read the comment"
	s.wantRows(againRow, niceRow)
	s.wantComments("again again", "nice nice")
	s.wantStatuses()
	if got := text(s.get("/")); strings.Contains(got, " done, about") || strings.Contains(got, "Nothing for today") {
		t.Errorf("only earlier work:\n%s", got)
	}

	// Today's count leaves earlier work out.
	s.wantCode(s.publish(today, file("new", "10:00")), 200)
	s.wantText("/", "0 of 1 done, about 15 minutes left")

	s.at(today + " 09:00")
	s.wantText("/e/nice", "submitted at 09:00 on 28 December Nice work good")
	s.wantText("/e/again", "Take another look look")
	s.at(today + " 23:59")
	s.wantComments("again again")
	s.wantRows("Late T: new French, 15 min Start", againRow, niceRow)

	s.at(tomorrow + " 00:00")
	s.wantRows(againRow)
	s.wantRowsAt("/?date="+yesterday, againRow, niceRow,
		"Done T: plain French, submitted at 09:00 on 28 December See my answer")
	s.wantCode(s.answer("again", "y"), 303)
	s.wantText("/e/again", "Done, submitted at 00:00")
	s.wantRows("Done T: again French, submitted at 00:00 See my answer")
	s.wantComments()
	s.wantTable("/admin?date="+yesterday,
		"10:00 T: again French, 15 min None 0 09:00 last 00:00 on 30 December On time",
		"13:00 T: nice French, 15 min None 0 09:00 On time Nice work",
		"16:00 T: plain French, 15 min None 0 09:00 On time")

	s.at("2026-12-31 00:00")
	s.wantRows()
	s.wantRowsAt("/?date="+yesterday,
		"Done T: again French, submitted at 00:00 on 30 December See my answer",
		niceRow,
		"Done T: plain French, submitted at 09:00 on 28 December See my answer")
	s.wantText("/e/nice", "Nice work good")
}

func TestCommentAPIShape(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("a", "10:00")), 200)
	s.submit("a", "x")
	s.at(today + " 20:00")
	s.wantCode(s.comment("a", 1, "again", "look"), 303)
	s.wantContains(s.get("/api/today"), `"comments":[{"exercise_id":"a","title":"T: a","subject":"French",`+
		`"kind":"again","label":"Take another look","sent_at":"2026-12-29T20:00:00+01:00"}]}`)
}

func TestCommentRefused(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("a", "10:00"), file("open", "10:00")), 200)
	s.submit("a", "first")

	s.wantRedirect(s.do("POST", "/admin/e/a/comment", ""), "/admin/login")
	s.wantCode(s.comment("unknown", 1, "nice", ""), 404)
	s.wantCode(s.comment("a", 1, "bad", "x"), 400)
	s.wantCode(s.commentForm("a", url.Values{"version": {"x"}, "kind": {"nice"}}), 400)
	s.wantCode(s.comment("a", 1, "nice", strings.Repeat("x", maxBody)), 413)
	s.wantCode(s.comment("open", 1, "nice", "x"), 409)
	w := s.comment("a", 1, "again", " \r\n")
	s.wantCode(w, 422)
	s.wantContains(w.Body.String(), "Write what to look at, then send.", "aria-invalid")
	s.wantCode(s.comment("a", 1, "nice", "kept"), 303)

	s.submit("a", "second")
	for _, typed := range []string{"typed <b>text</b>", ""} { // a blank text must not hide the newer answer
		w = s.comment("a", 1, "again", typed)
		s.wantCode(w, 409)
		s.wantContains(w.Body.String(), "your kid submitted a newer answer", `name="version" value="2"`, "<p>second</p>")
	}
	s.wantContains(s.comment("a", 1, "nice", "typed <b>text</b>").Body.String(), ">\ntyped &lt;b&gt;text&lt;/b&gt;</textarea>")
	w = s.comment("a", 1, "remove", "")
	s.wantCode(w, 409)
	s.wantContains(w.Body.String(), "your kid submitted a newer answer")
	if strings.Contains(w.Body.String(), "aria-invalid") {
		t.Error("409 marks the text as invalid")
	}
	s.wantCount(1, "comments WHERE version = 1 AND text = 'kept'")
	s.wantCount(1, "comments")
}

func TestCommentForm(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("a", "10:00")), 200)
	if got := s.admin("/admin/e/a"); strings.Contains(got, "/comment") {
		t.Errorf("comment form without a submission:\n%s", got)
	}
	s.submit("a", "x")
	if got := s.admin("/admin/e/a"); strings.Contains(got, "Remove") {
		t.Errorf("Remove without a comment:\n%s", got)
	}
	s.at(today + " 20:00")
	s.wantCode(s.comment("a", 1, "nice", "\r\n**good** $x^2$"), 303)
	got := s.admin("/admin/e/a")
	s.wantContains(got, ">\n\n**good** $x^2$</textarea>", `value="remove"`,
		`<strong>good</strong> <span class="math inline">x^2</span>`)
	s.wantContains(text(got), `Sent as "Nice work" at 20:00 good x^2`)

	s.wantCode(s.comment("a", 1, "nice", " \r\n"), 303)
	if got := s.admin("/admin/e/a"); strings.Contains(got, `class="comment`) {
		t.Errorf("empty box for a comment without text:\n%s", got)
	}
}

func TestCommentEscapes(t *testing.T) {
	const script = "<script>alert(1)</script>"
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("a", "10:00")), 200)
	s.submit("a", "x")
	for _, comment := range []string{script, "$" + script + "$", "$$" + script + "$$"} {
		s.wantCode(s.comment("a", 1, "nice", comment), 303)
		for path, got := range map[string]string{"/e/a": s.get("/e/a"), "/admin/e/a": s.admin("/admin/e/a")} {
			if strings.Contains(got, "<script>alert") {
				t.Errorf("comment %s runs on %s:\n%s", comment, path, got)
			}
			s.wantContains(text(got), script)
		}
		if n := strings.Count(html.UnescapeString(s.admin("/admin/e/a")), script); n != 2 {
			t.Errorf("comment %s: shown %d times on the admin page, want rendered and in the box", comment, n)
		}
	}
}
