package exercise

import (
	"strings"
	"testing"
	"time"

	"github.com/f1code/easyfunlearning/internal/settings"
)

func defaults(t *testing.T) settings.Settings {
	s, err := settings.FromEnv(func(k string) string {
		return map[string]string{
			"EFL_API_TOKEN":   "x",
			"EFL_ADMIN_HASH":  "pbkdf2-sha256:1:" + strings.Repeat("A", 22) + ":" + strings.Repeat("A", 43),
			"EFL_SESSION_KEY": "0123456789abcdef0123456789abcdef",
		}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// at reads Brussels winter time and returns UTC, as the store will.
func at(t *testing.T, s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	v, err := time.Parse("2006-01-02 15:04:05 -07:00", s+" +01:00")
	if err != nil {
		t.Fatal(err)
	}
	return v.UTC()
}

func TestDueAt(t *testing.T) {
	s := defaults(t)
	for published, want := range map[string]string{
		"2026-12-28 20:00:00": "2026-12-29 10:00:00",
		"2026-12-29 11:30:00": "2026-12-29 11:30:00",
	} {
		if got := DueAt(day, "10:00", at(t, published), s); !got.Equal(at(t, want)) {
			t.Errorf("published %s: due %s, want %s", published, got, want)
		}
	}
}

func TestStatusOf(t *testing.T) {
	s := defaults(t)
	due := DueAt(day, "13:00", at(t, "2026-12-28 20:00:00"), s)
	for _, c := range []struct {
		submitted, now string
		want           Status
	}{
		{"", "2026-12-29 12:59:59", NotDue},
		{"", "2026-12-29 13:00:00", DueNow},
		{"", "2026-12-29 13:00:01", DueNow},
		{"", "2026-12-29 13:59:59", DueNow},
		{"", "2026-12-29 14:00:00", Late},
		{"", "2026-12-29 14:00:01", Late},
		{"", "2026-12-29 18:59:59", Late},
		{"", "2026-12-29 19:00:00", Missing},
		{"", "2026-12-29 19:00:01", Missing},
		{"", "2026-12-30 09:00:00", Missing},
		{"2026-12-29 08:00:00", "2026-12-29 08:00:00", OnTime},
		{"2026-12-29 13:59:59", "2026-12-29 13:59:59", OnTime},
		{"2026-12-29 13:59:59", "2026-12-29 14:00:00", OnTime},
		{"2026-12-29 13:59:59", "2026-12-29 19:00:00", OnTime},
		{"2026-12-29 13:59:59", "2027-01-05 09:00:00", OnTime},
		{"2026-12-29 14:00:00", "2026-12-29 14:00:00", SubmittedLate},
		{"2026-12-29 14:00:01", "2026-12-29 14:00:01", SubmittedLate},
		{"2026-12-29 19:30:00", "2026-12-29 19:30:00", SubmittedLate},
		{"2026-12-29 19:30:00", "2026-12-30 09:00:00", SubmittedLate},
	} {
		if got := StatusOf(day, due, at(t, c.submitted), at(t, c.now), s); got != c.want {
			t.Errorf("submitted %q, now %s: got %s, want %s", c.submitted, c.now, got, c.want)
		}
	}
}

func TestTooLate(t *testing.T) {
	s := defaults(t)
	for due, want := range map[string]bool{
		"2026-12-29 18:00:00": false,
		"2026-12-29 18:00:01": true,
	} {
		if got := TooLate(day, at(t, due), s); got != want {
			t.Errorf("due %s: got %v", due, got)
		}
	}
}
