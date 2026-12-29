// Package settings reads the server's configuration from environment variables.
package settings

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/f1code/easyfunlearning/internal/password"
)

// Settings marshals to what the open API may show; everything else is json:"-".
type Settings struct {
	Timezone         string   `json:"timezone"`
	Checkins         []string `json:"checkins"` // sorted, HH:MM
	LateAfterMinutes int      `json:"late_after_minutes"`
	MissingAfter     string   `json:"missing_after"` // HH:MM
	SnoozeMinutes    int      `json:"snooze_minutes"`
	WorkingMinutes   int      `json:"working_minutes"`

	Location *time.Location `json:"-"`
	DBPath   string         `json:"-"`
	APIToken string         `json:"-"`
	Port     string         `json:"-"`

	AdminHash  password.Hash `json:"-"`
	SessionKey string        `json:"-"`
}

// FromEnv treats an optional variable that is set but empty as unset.
func FromEnv(getenv func(string) string) (Settings, error) {
	get := func(name, def string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return def
	}
	var errs []error
	fail := func(name string, err error) {
		errs = append(errs, fmt.Errorf("%s: %w", name, err))
	}
	minutes := func(name, def string) int {
		v := get(name, def)
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			fail(name, fmt.Errorf("%q is not a whole number of minutes, 1 or more", v))
		}
		return n
	}

	s := Settings{
		Timezone:         get("EFL_TIMEZONE", "Europe/Brussels"),
		Checkins:         strings.Split(get("EFL_CHECKINS", "10:00,13:00,16:00"), ","),
		LateAfterMinutes: minutes("EFL_LATE_AFTER_MINUTES", "60"),
		MissingAfter:     get("EFL_MISSING_AFTER", "19:00"),
		SnoozeMinutes:    minutes("EFL_SNOOZE_MINUTES", "5"),
		WorkingMinutes:   minutes("EFL_WORKING_MINUTES", "30"),
		DBPath:           get("EFL_DB", "/data/easyfunlearning.db"),
		APIToken:         getenv("EFL_API_TOKEN"),
		Port:             get("PORT", "5000"),
		SessionKey:       getenv("EFL_SESSION_KEY"),
	}

	var err error
	if s.Location, err = time.LoadLocation(s.Timezone); err != nil {
		fail("EFL_TIMEZONE", err)
	} else if s.Timezone == "Local" { // LoadLocation accepts it, but it names no zone
		fail("EFL_TIMEZONE", errors.New("unknown time zone Local"))
	}
	if s.APIToken == "" {
		fail("EFL_API_TOKEN", errors.New("required"))
	}
	if s.AdminHash, err = password.Parse(getenv("EFL_ADMIN_HASH")); err != nil {
		fail("EFL_ADMIN_HASH", err)
	}
	if len(s.SessionKey) < 32 {
		fail("EFL_SESSION_KEY", errors.New("required, 32 characters or more"))
	}
	missing, err := minuteOfDay(s.MissingAfter)
	if err != nil {
		fail("EFL_MISSING_AFTER", err)
	}
	slices.Sort(s.Checkins)
	for i, c := range s.Checkins {
		if i > 0 && c == s.Checkins[i-1] {
			fail("EFL_CHECKINS", fmt.Errorf("duplicate %q", c))
		}
		if _, err := minuteOfDay(c); err != nil {
			fail("EFL_CHECKINS", err)
		}
	}
	if len(errs) > 0 {
		return Settings{}, errors.Join(errs...)
	}

	// The last check-in is the latest, so it decides for all.
	last := s.Checkins[len(s.Checkins)-1]
	if m, _ := minuteOfDay(last); s.LateAfterMinutes > missing-m {
		return Settings{}, fmt.Errorf("EFL_CHECKINS: %s + EFL_LATE_AFTER_MINUTES (%d) falls after EFL_MISSING_AFTER (%s)",
			last, s.LateAfterMinutes, s.MissingAfter)
	}
	return s, nil
}

func minuteOfDay(hhmm string) (int, error) {
	t, err := time.Parse("15:04", hhmm)
	if err != nil || len(hhmm) != 5 { // Parse accepts 9:00
		return 0, fmt.Errorf("%q is not a time in HH:MM", hhmm)
	}
	return t.Hour()*60 + t.Minute(), nil
}
