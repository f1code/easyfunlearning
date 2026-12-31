package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	yesterday = "2026-12-28"
	reported  = "reported by the kid's computer"
)

var tableRow = regexp.MustCompile(`(?s)<tr>.*?</tr>`)

func (s *site) admin(path string) string {
	s.t.Helper()
	w := s.adminGet(path)
	s.wantCode(w, 200)
	return w.Body.String()
}

func (s *site) wantDay(path string, want ...string) {
	s.t.Helper()
	s.wantContains(text(s.admin(path)), want...)
}

func (s *site) wantDayLacks(path string, unwanted ...string) {
	s.t.Helper()
	got := text(s.admin(path))
	for _, u := range unwanted {
		if strings.Contains(got, u) {
			s.t.Errorf("GET %s shows %q:\n%s", path, u, got)
		}
	}
}

func (s *site) wantTable(path string, want ...string) {
	s.t.Helper()
	var got []string
	for _, row := range tableRow.FindAllString(s.admin(path), -1)[1:] {
		got = append(got, text(row))
	}
	if !slices.Equal(got, want) {
		s.t.Errorf("GET %s rows:\n%s\nwant:\n%s", path, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func (s *site) event(clock, kind, id string) {
	s.t.Helper()
	s.at(clock)
	s.wantCode(s.open("POST", "/api/events", `{"kind":"`+kind+`","exercise_ids":["`+id+`"]}`), 204)
}

func (s *site) seen(clocks ...string) {
	s.t.Helper()
	for _, clock := range clocks {
		s.at(clock)
		s.wantCode(s.open("GET", "/api/today", ""), 200)
	}
}

func TestDayStatuses(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantRedirect(s.do("GET", "/admin?date="+today, ""), "/admin/login")
	s.wantCode(s.publish(today, file("a", "10:00"), file("b", "10:00"), file("c", "10:00"),
		file("d", "13:00"), file("e", "16:00")), 200)
	s.wantCode(s.answer("a", "x"), 303)
	s.at(today + " 11:00")
	s.wantCode(s.answer("b", "x"), 303)
	s.wantCode(s.answer("a", "resubmitted"), 303)

	s.at(today + " 13:05")
	s.wantStatuses("a on_time", "b submitted_late", "c late", "d due_now", "e not_due")
	s.wantTable("/admin",
		"10:00 T: a French, 15 min None 0 09:00 last 11:00 On time",
		"10:00 T: b French, 15 min None 0 11:00 Late",
		"10:00 T: c French, 15 min None 0 Not yet Late, not submitted",
		"13:00 T: d French, 15 min None 0 Not yet Due now",
		"16:00 T: e French, 15 min None 0 Not yet Not due yet")
	s.wantDay("/admin", "Tuesday 29 December 2026 2 of 5 submitted", reported)
	s.wantDayLacks("/admin", "missing", "Today")

	s.at(today + " 19:00")
	s.wantStatuses("a on_time", "b submitted_late", "c missing", "d missing", "e missing")
	s.wantTable("/admin",
		"10:00 T: a French, 15 min None 0 09:00 last 11:00 On time",
		"10:00 T: b French, 15 min None 0 11:00 Late",
		"10:00 T: c French, 15 min None 0 Not yet Missing",
		"13:00 T: d French, 15 min None 0 Not yet Missing",
		"16:00 T: e French, 15 min None 0 Not yet Missing")
}

func TestDayPastAndFuture(t *testing.T) {
	s := newSite(t, yesterday+" 09:00")
	s.wantCode(s.publish(yesterday, file("a", "10:00"), file("b", "13:00"), file("c", "16:00")), 200)
	s.wantCode(s.publish(tomorrow, file("later", "10:00")), 200)
	s.wantCode(s.answer("a", "x"), 303)
	s.wantCode(s.answer("b", "x"), 303)
	s.at(today + " 08:00")
	s.wantTable("/admin?date="+yesterday,
		"10:00 T: a French, 15 min None 0 09:00 On time",
		"13:00 T: b French, 15 min None 0 09:00 On time",
		"16:00 T: c French, 15 min None 0 Not yet Missing")
	s.wantDay("/admin?date="+yesterday, "2 of 3 submitted, 1 missing")
	s.wantTable("/admin?date="+tomorrow, "10:00 T: later French, 15 min None 0 Not yet Not due yet")
	s.wantDayLacks("/admin?date="+tomorrow, "The reminder app", "Reminder app")
}

func TestDayEvents(t *testing.T) {
	s := newSite(t, today+" 09:00")
	s.wantCode(s.publish(today, file("b", "13:00")), 200)
	s.at(today + " 11:30")
	s.wantCode(s.publish(today, file("a", "10:00")), 200)
	s.event(today+" 13:00", "reminded", "b")
	s.event(today+" 13:00", "snoozed", "b")
	s.event(today+" 13:05", "reminded", "b")
	s.event(today+" 13:05", "snoozed", "b")
	s.event(today+" 13:10", "started", "b")
	s.wantTable("/admin",
		"10:00 due 11:30 T: a French, 15 min None 0 Not yet Late, not submitted",
		"13:00 T: b French, 15 min 13:00 2 Not yet Due now")
}

func TestDaySeen(t *testing.T) {
	const notSeen = "The reminder app was not seen this day."
	s := newSite(t, today+" 12:00")
	s.seen(yesterday + " 23:59")
	s.at(today + " 12:00")
	s.wantDay("/admin", "Nothing published for this day.", notSeen)

	s.seen(today+" 12:00", today+" 12:10", today+" 12:21")
	s.at(today + " 12:31")
	s.now = s.now.Add(time.Second / 2)
	s.wantDay("/admin", "Reminder app "+reported+" First seen at 12:00, last seen at 12:21. "+
		"Not seen from 12:10 to 12:21: closed, or the computer was off.")
	s.wantDayLacks("/admin", notSeen, "Not seen from 12:00", "Not seen since")

	const since = "Not seen since 12:21: closed, or the computer was off."
	s.at(today + " 12:32")
	s.wantDay("/admin", since)
	s.at(tomorrow + " 12:32")
	s.wantDay("/admin?date="+today, "last seen at 12:21.")
	s.wantDayLacks("/admin?date="+today, since)
	s.wantDay("/admin?date="+yesterday, "First seen at 23:59, last seen at 23:59.")
}

func TestDayNavigation(t *testing.T) {
	const first, last = "2026-12-20", "2027-01-05"
	s := newSite(t, first+" 09:00")
	s.wantCode(s.publish(first, file("first", "10:00")), 200)
	s.wantCode(s.publish(today, file("a", "10:00")), 200)
	s.wantCode(s.publish(last, file("last", "10:00")), 200)
	s.at(today + " 09:00")
	link := regexp.MustCompile(`<a class="button" href="(/admin(?:\?[^"]*)?)">([^<]*)</a>`)
	for path, want := range map[string][]string{
		"/admin":                 {"Previous day /admin?date=" + first, "Next day /admin?date=" + last},
		"/admin?date=" + first:   {"Next day /admin?date=" + today, "Today /admin"},
		"/admin?date=" + last:    {"Previous day /admin?date=" + today, "Today /admin"},
		"/admin?date=2026-12-25": {"Previous day /admin?date=" + first, "Next day /admin?date=" + today, "Today /admin"},
	} {
		var got []string
		for _, m := range link.FindAllStringSubmatch(s.admin(path), -1) {
			got = append(got, m[2]+" "+m[1])
		}
		if !slices.Equal(got, want) {
			t.Errorf("GET %s links %q, want %q", path, got, want)
		}
	}
	s.wantDay("/admin?date=2026-12-25", "Nothing published for this day.")
	s.wantDayLacks("/admin?date=2026-12-25", " submitted")
}

func TestDayMalformedDate(t *testing.T) {
	s := newSite(t, today+" 09:00")
	session := newSession(sessionKey, s.now.Add(time.Hour))
	for _, date := range []string{"nonsense", "", "2026-02-30", "2026-1-5"} {
		s.wantCode(s.withSession("GET", "/admin?date="+date, session), 400)
	}
}

func TestDayStartWhenMidnightIsSkipped(t *testing.T) {
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	for date, want := range map[string]string{
		"2026-09-05": "2026-09-05T00:00:00-04:00",
		"2026-09-06": "2026-09-06T01:00:00-03:00",
		"2026-09-07": "2026-09-07T00:00:00-03:00",
	} {
		day, err := time.Parse(time.DateOnly, date)
		if err != nil {
			t.Fatal(err)
		}
		if got := dayStart(day, loc).Format(time.RFC3339); got != want {
			t.Errorf("%s starts at %s, want %s", date, got, want)
		}
	}
}
