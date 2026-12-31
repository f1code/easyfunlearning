package store

import (
	"database/sql"
	"errors"
	"slices"
	"time"
)

// KidExercise has no parent notes, so that no kid page or open API
// response can show them.
type KidExercise struct {
	ID             string
	Date           string // YYYY-MM-DD
	Title          string
	Subject        string
	Checkin        string // HH:MM
	Minutes        int
	Body           string
	FirstPublished time.Time
	FirstSubmitted time.Time // zero without submission
	LastSubmitted  time.Time // zero without submission
	Comment        *Comment  // on the latest version, nil without one
}

// The kinds of Comment.
const (
	Nice  = "nice"  // for information
	Again = "again" // needs a new answer
)

// Comment is the parent's comment on one version of an answer.
type Comment struct {
	Kind   string // Nice or Again
	Text   string // Markdown
	SentAt time.Time
	Seen   bool
}

const commentColumns = `coalesce(c.kind, ''), coalesce(c.text, ''), coalesce(c.sent_at, 0), c.seen_at IS NOT NULL`

// commentScan takes commentColumns, which a LEFT JOIN blanks without a comment.
type commentScan struct {
	Comment
	sent int64
}

func (c *commentScan) dest() []any { return []any{&c.Kind, &c.Text, &c.sent, &c.Seen} }

func (c *commentScan) comment() *Comment {
	if c.Kind == "" {
		return nil
	}
	c.SentAt = time.Unix(c.sent, 0)
	return &c.Comment
}

const kidColumns = `id, date, title, subject, checkin, minutes, body, first_published_at,
	coalesce((SELECT submitted_at FROM submissions WHERE exercise_id = id AND version = 1), 0),
	coalesce((SELECT max(submitted_at) FROM submissions WHERE exercise_id = id), 0),
	` + commentColumns

const kidFrom = `exercises LEFT JOIN comments c ON c.exercise_id = id
	AND c.version = (SELECT max(version) FROM submissions WHERE exercise_id = id)`

// scan reads kidColumns, then any more columns into extra.
func (e *KidExercise) scan(scan func(...any) error, extra ...any) error {
	var published, first, last int64
	var c commentScan
	if err := scan(slices.Concat([]any{&e.ID, &e.Date, &e.Title, &e.Subject, &e.Checkin, &e.Minutes, &e.Body,
		&published, &first, &last}, c.dest(), extra)...); err != nil {
		return err
	}
	e.Comment = c.comment()
	e.FirstPublished = time.Unix(published, 0)
	if first != 0 {
		e.FirstSubmitted, e.LastSubmitted = time.Unix(first, 0), time.Unix(last, 0)
	}
	return nil
}

// KidExercises returns the exercises of one day, ordered by check-in and id.
func (s *Store) KidExercises(date string) ([]KidExercise, error) {
	return s.kidExercises("date = ?", date)
}

// KidExercise returns ErrNotFound for an unknown id and for an exercise after date.
func (s *Store) KidExercise(id, date string) (KidExercise, error) {
	var e KidExercise
	err := e.scan(s.db.QueryRow(`SELECT `+kidColumns+` FROM `+kidFrom+` WHERE id = ? AND date <= ?`, id, date).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return e, err
}

// OpenToKid returns the kid's list on date, which starts at dayStart, ordered by date,
// check-in and id: that day's exercises, and earlier ones with a comment to read or
// answer. Earlier work stays for the rest of the day in which the kid opened a "nice"
// comment or submitted an answer.
func (s *Store) OpenToKid(date string, dayStart time.Time) ([]KidExercise, error) {
	return s.kidExercises(`date = ?1 OR date < ?1 AND (
		c.kind = 'again'
		OR c.kind = 'nice' AND (c.seen_at IS NULL OR c.seen_at >= ?2)
		OR (SELECT max(submitted_at) FROM submissions WHERE exercise_id = id) >= ?2)`, date, dayStart.Unix())
}

func (s *Store) kidExercises(where string, args ...any) ([]KidExercise, error) {
	rows, err := s.db.Query(`SELECT `+kidColumns+`
		FROM `+kidFrom+` WHERE `+where+` ORDER BY date, checkin, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var day []KidExercise
	for rows.Next() {
		var e KidExercise
		if err := e.scan(rows.Scan); err != nil {
			return nil, err
		}
		day = append(day, e)
	}
	return day, rows.Err()
}

// MarkSeen records that the kid opened the page with the exercise's comments.
func (s *Store) MarkSeen(exerciseID string, now time.Time) error {
	_, err := s.db.Exec(`UPDATE comments SET seen_at = ? WHERE exercise_id = ? AND seen_at IS NULL`,
		now.Unix(), exerciseID)
	return err
}

type Version struct {
	Number      int
	Answer      string
	SubmittedAt time.Time
	Comment     *Comment // nil without one
}

// Versions returns the submissions of an exercise, latest first.
func (s *Store) Versions(exerciseID string) ([]Version, error) {
	rows, err := s.db.Query(`SELECT s.version, answer, submitted_at, `+commentColumns+`
		FROM submissions s LEFT JOIN comments c ON c.exercise_id = s.exercise_id AND c.version = s.version
		WHERE s.exercise_id = ? ORDER BY s.version DESC`, exerciseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var versions []Version
	for rows.Next() {
		var v Version
		var submitted int64
		var c commentScan
		if err := rows.Scan(append([]any{&v.Number, &v.Answer, &submitted}, c.dest()...)...); err != nil {
			return nil, err
		}
		v.Comment = c.comment()
		v.SubmittedAt = time.Unix(submitted, 0)
		versions = append(versions, v)
	}
	return versions, rows.Err()
}
