package store

import "time"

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
}

const kidColumns = `id, date, title, subject, checkin, minutes, body, first_published_at,
	coalesce((SELECT submitted_at FROM submissions WHERE exercise_id = id AND version = 1), 0),
	coalesce((SELECT max(submitted_at) FROM submissions WHERE exercise_id = id), 0)`

// scan reads kidColumns, then any more columns into extra.
func (e *KidExercise) scan(scan func(...any) error, extra ...any) error {
	var published, first, last int64
	if err := scan(append([]any{&e.ID, &e.Date, &e.Title, &e.Subject, &e.Checkin, &e.Minutes, &e.Body,
		&published, &first, &last}, extra...)...); err != nil {
		return err
	}
	e.FirstPublished = time.Unix(published, 0)
	if first != 0 {
		e.FirstSubmitted, e.LastSubmitted = time.Unix(first, 0), time.Unix(last, 0)
	}
	return nil
}

// KidExercises returns the exercises of one day, ordered by check-in and id.
func (s *Store) KidExercises(date string) ([]KidExercise, error) {
	rows, err := s.db.Query(`SELECT `+kidColumns+`
		FROM exercises WHERE date = ? ORDER BY checkin, id`, date)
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

type Version struct {
	Number      int
	Answer      string
	SubmittedAt time.Time
}

// Versions returns the submissions of an exercise, latest first.
func (s *Store) Versions(exerciseID string) ([]Version, error) {
	rows, err := s.db.Query(`SELECT version, answer, submitted_at FROM submissions
		WHERE exercise_id = ? ORDER BY version DESC`, exerciseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var versions []Version
	for rows.Next() {
		var v Version
		var submitted int64
		if err := rows.Scan(&v.Number, &v.Answer, &submitted); err != nil {
			return nil, err
		}
		v.SubmittedAt = time.Unix(submitted, 0)
		versions = append(versions, v)
	}
	return versions, rows.Err()
}
