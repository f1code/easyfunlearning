package web

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// open sends a request without the API token, as the reminder does.
func (s *site) open(method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w
}

func (s *site) wantCount(want int64, from string) {
	s.t.Helper()
	if n := s.query("SELECT count(*) FROM " + from); n != want {
		s.t.Errorf("%d rows in %s, want %d", n, from, want)
	}
}

// wantStatuses takes "id status" pairs in the order of the response.
func (s *site) wantStatuses(want ...string) {
	s.t.Helper()
	var body struct{ Exercises []struct{ ID, Status string } }
	if err := json.Unmarshal([]byte(s.get("/api/today")), &body); err != nil {
		s.t.Fatal(err)
	}
	var got []string
	for _, e := range body.Exercises {
		got = append(got, e.ID+" "+e.Status)
	}
	if !slices.Equal(got, want) {
		s.t.Errorf("got %q, want %q", got, want)
	}
}

func TestAPITodayShape(t *testing.T) {
	const settings = `{"settings":{"timezone":"Europe/Brussels","checkins":["10:00","13:00","16:00"],` +
		`"late_after_minutes":60,"missing_after":"19:00","snooze_minutes":5,"working_minutes":30},`
	s := newSite(t, today+" 09:00")
	want := func(want string) {
		t.Helper()
		w := s.open("GET", "/api/today", "")
		s.wantCode(w, 200)
		if got := strings.TrimSpace(w.Body.String()); got != settings+want {
			t.Errorf("got  %s\nwant %s", got, settings+want)
		}
	}
	want(`"server_time":"2026-12-29T09:00:00+01:00","date":"2026-12-29","exercises":[],"comments":[]}`)

	s.wantCode(s.publish(today, file("b", "13:00")), 200)
	s.wantCode(s.publish(tomorrow, file("tomorrow", "10:00")), 200)
	s.at(today + " 11:30")
	s.wantCode(s.publish(today, file("a", "10:00")), 200)
	s.at(today + " 12:00")
	s.wantCode(s.answer("a", "first"), 303)
	s.at(today + " 13:05")
	s.wantCode(s.answer("a", "second"), 303)
	want(`"server_time":"2026-12-29T13:05:00+01:00","date":"2026-12-29","exercises":[` +
		`{"id":"a","title":"T: a","subject":"French","checkin":"10:00","minutes":15,"status":"on_time",` +
		`"due_at":"2026-12-29T11:30:00+01:00","submitted_at":"2026-12-29T12:00:00+01:00","question":"Question a\n"},` +
		`{"id":"b","title":"T: b","subject":"French","checkin":"13:00","minutes":15,"status":"due_now",` +
		`"due_at":"2026-12-29T13:00:00+01:00","submitted_at":null,"question":"Question b\n"}],"comments":[]}`)
}

func TestAPITodayAgreesWithTodayPage(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("a", "10:00"), file("b", "10:00"), file("c", "10:00"),
		file("d", "13:00"), file("e", "16:00")), 200)
	s.wantCode(s.answer("a", "x"), 303)
	s.at(today + " 11:00")
	s.wantCode(s.answer("b", "x"), 303)

	s.at(today + " 13:05")
	s.wantStatuses("a on_time", "b submitted_late", "c late", "d due_now", "e not_due")
	s.wantRows(
		"Late T: c French, 15 min Start",
		"Due now T: d French, 15 min. Late after 14:00. Start",
		"Due at 16:00 T: e French, 15 min Do it early",
		"Done T: a French, submitted at 09:00 See my answer",
		"Done T: b French, submitted at 11:00 See my answer")

	s.at(today + " 19:00")
	s.wantStatuses("a on_time", "b submitted_late", "c missing", "d missing", "e missing")
	s.wantRows(
		"Late T: c French, 15 min Start",
		"Late T: d French, 15 min Start",
		"Late T: e French, 15 min Start",
		"Done T: a French, submitted at 09:00 See my answer",
		"Done T: b French, submitted at 11:00 See my answer")
}

// Publish order and check-in order both differ from due order here.
func TestAPITodayOrder(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("noon", "13:00")), 200)
	s.at(today + " 13:30")
	s.wantCode(s.publish(today, file("morning", "10:00"), file("afternoon", "16:00")), 200)
	s.wantStatuses("noon due_now", "morning due_now", "afternoon not_due")
}

func TestLastSeen(t *testing.T) {
	s := newSite(t, today+" 10:00")
	s.wantCode(s.do("GET", "/api/today", ""), 200)
	s.wantCount(0, "checkins_seen")
	s.wantCode(s.open("GET", "/api/today", ""), 200)
	s.at(today + " 10:01")
	s.wantCode(s.open("GET", "/api/today", ""), 200)
	s.wantCount(2, "checkins_seen")
	if at := s.query("SELECT max(at) FROM checkins_seen"); at != s.now.Unix() {
		t.Errorf("last seen %d, want %d", at, s.now.Unix())
	}

	r := httptest.NewRequest("GET", "/api/today", nil)
	r.Header.Set("Authorization", "Bearer wrong")
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	s.wantCode(w, 200)
	s.wantCount(3, "checkins_seen")
}

func TestEvents(t *testing.T) {
	s := newSite(t, "2026-12-28 09:00")
	s.wantCode(s.publish("2026-12-28", file("yesterday", "10:00")), 200)
	s.wantCode(s.publish(tomorrow, file("tomorrow", "10:00")), 200)
	s.at(today + " 09:00")
	s.wantCode(s.publish(today, file("a", "10:00"), file("b", "10:00"), file("c", "10:00")), 200)

	for body, want := range map[string]int{
		`{"kind":"closed","exercise_ids":["a"]}`: 400,
		`{"exercise_ids":["a"]}`:                 400,
		`{"kind":"snoozed","exercise_ids":[]}`:   400,
		`{"kind":"snoozed"}`:                     400,
		`{"kind":"snoozed","exercise_ids":["a"]`: 400,
		strings.Repeat(" ", 200<<10+1):           413,
	} {
		s.wantCode(s.open("POST", "/api/events", body), want)
	}
	unknown := s.open("POST", "/api/events", `{"kind":"snoozed","exercise_ids":["a","unknown"]}`)
	s.wantCode(unknown, 404)
	for _, id := range []string{"yesterday", "tomorrow"} {
		w := s.open("POST", "/api/events", `{"kind":"snoozed","exercise_ids":["a","`+id+`"]}`)
		if w.Code != 404 || w.Body.String() != unknown.Body.String() {
			t.Errorf("%s: %d %s", id, w.Code, w.Body)
		}
	}
	s.wantCount(0, "events")

	s.at(today + " 10:07")
	for _, kind := range []string{"reminded", "snoozed", "started"} {
		s.wantCode(s.open("POST", "/api/events", `{"kind":"`+kind+`","exercise_ids":["a","b","c","a"]}`), 204)
		if n := s.query("SELECT count(DISTINCT exercise_id) FROM events WHERE kind = '" + kind + "'"); n != 3 {
			t.Errorf("%s: events for %d exercises, want 3", kind, n)
		}
	}
	s.wantCount(9, "events")
	s.wantCount(9, "events WHERE at = unixepoch('2026-12-29 09:07')")
	s.wantCount(0, "checkins_seen")
}
