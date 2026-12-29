package exercise

import (
	"time"

	"github.com/f1code/easyfunlearning/internal/settings"
)

type Status string

const (
	OnTime        Status = "on_time"
	SubmittedLate Status = "submitted_late"
	NotDue        Status = "not_due"
	DueNow        Status = "due_now"
	Late          Status = "late"
	Missing       Status = "missing"
)

// DueAt is the check-in, or the first publish if that came later.
func DueAt(date, checkin string, firstPublished time.Time, s settings.Settings) time.Time {
	due := clock(date, checkin, s)
	if firstPublished.After(due) {
		return firstPublished
	}
	return due
}

// StatusOf takes a zero firstSubmitted for an exercise without submission. A
// boundary instant belongs to the later state.
func StatusOf(date string, due, firstSubmitted, now time.Time, s settings.Settings) Status {
	late := LateAt(due, s)
	switch {
	case !firstSubmitted.IsZero() && firstSubmitted.Before(late):
		return OnTime
	case !firstSubmitted.IsZero():
		return SubmittedLate
	case now.Before(due):
		return NotDue
	case now.Before(late):
		return DueNow
	case now.Before(clock(date, s.MissingAfter, s)):
		return Late
	}
	return Missing
}

// TooLate reports that an exercise would turn missing before it turns late.
func TooLate(date string, due time.Time, s settings.Settings) bool {
	return LateAt(due, s).After(clock(date, s.MissingAfter, s))
}

// LateAt is the instant from which an exercise counts as late.
func LateAt(due time.Time, s settings.Settings) time.Time {
	return due.Add(time.Duration(s.LateAfterMinutes) * time.Minute)
}

// clock panics on malformed input, because a wrong time would give a wrong status
// silently. settings.FromEnv and ParseDay check the values, but ParseDay blanks a
// check-in that has a problem: skip those.
func clock(date, hhmm string, s settings.Settings) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", date+" "+hhmm, s.Location)
	if err != nil {
		panic(err)
	}
	return t
}
