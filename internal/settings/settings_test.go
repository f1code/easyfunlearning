package settings

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func from(env map[string]string) (Settings, error) {
	full := map[string]string{
		"EFL_API_TOKEN":   "s3cret",
		"EFL_ADMIN_HASH":  "pbkdf2-sha256:1:" + strings.Repeat("A", 22) + ":" + strings.Repeat("A", 43),
		"EFL_SESSION_KEY": strings.Repeat("k", 32),
	}
	for k, v := range env {
		full[k] = v
	}
	return FromEnv(func(k string) string { return full[k] })
}

func TestDefaultsAndJSON(t *testing.T) {
	s, err := from(nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.DBPath != "/data/easyfunlearning.db" || s.Port != "5000" || s.APIToken != "s3cret" || s.Location.String() != "Europe/Brussels" {
		t.Errorf("private settings: db %q, port %q, location %v", s.DBPath, s.Port, s.Location)
	}
	got, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	// The exact JSON also proves that secrets, database path and port stay out.
	want := `{"timezone":"Europe/Brussels","checkins":["10:00","13:00","16:00"],"late_after_minutes":60,"missing_after":"19:00","snooze_minutes":5,"working_minutes":30}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestAccepted(t *testing.T) {
	s, err := from(map[string]string{"EFL_CHECKINS": "18:00,09:30", "EFL_TIMEZONE": ""})
	if err != nil {
		t.Fatal("late time equal to missing_after must pass:", err)
	}
	if !slices.Equal(s.Checkins, []string{"09:30", "18:00"}) {
		t.Errorf("check-ins not sorted: %v", s.Checkins)
	}
}

func TestRefused(t *testing.T) {
	for _, c := range []struct{ name, value string }{
		{"EFL_TIMEZONE", "Europe/Brussel"},
		{"EFL_TIMEZONE", "Local"},
		{"EFL_CHECKINS", "9:00"},
		{"EFL_CHECKINS", "24:00"},
		{"EFL_CHECKINS", "10:00, 13:00"},
		{"EFL_CHECKINS", ","},
		{"EFL_CHECKINS", "10:00,13:00,10:00"},
		{"EFL_CHECKINS", "18:01"},
		{"EFL_CHECKINS", "23:30"},
		{"EFL_MISSING_AFTER", "7pm"},
		{"EFL_MISSING_AFTER", "16:59"},
		{"EFL_LATE_AFTER_MINUTES", "0"},
		{"EFL_LATE_AFTER_MINUTES", "181"},
		{"EFL_LATE_AFTER_MINUTES", "9223372036854775807"},
		{"EFL_SNOOZE_MINUTES", "-1"},
		{"EFL_WORKING_MINUTES", "half"},
		{"EFL_API_TOKEN", ""},
		{"EFL_ADMIN_HASH", ""},
		{"EFL_ADMIN_HASH", "open sesame"},
		{"EFL_SESSION_KEY", ""},
		{"EFL_SESSION_KEY", strings.Repeat("k", 31)},
	} {
		t.Run(c.name+"="+c.value, func(t *testing.T) {
			_, err := from(map[string]string{c.name: c.value})
			if err == nil || !strings.Contains(err.Error(), c.name) {
				t.Errorf("want an error naming %s, got %v", c.name, err)
			}
		})
	}
}

func TestValidateCheckin(t *testing.T) {
	s := Settings{Checkins: []string{"10:00"}, LateAfterMinutes: 60, MissingAfter: "19:00"}
	for checkin, ok := range map[string]bool{"14:15": true, "18:00": true, "18:01": false, "9:00": false, "": false} {
		if err := s.ValidateCheckin(checkin); (err == nil) != ok {
			t.Errorf("%q: %v", checkin, err)
		}
	}
	s.MissingAfter = ""
	if s.ValidateCheckin("00:00") == nil {
		t.Error("a check-in passed without missing_after")
	}
}
