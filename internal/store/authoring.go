package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/f1code/easyfunlearning/internal/exercise"
	"github.com/f1code/easyfunlearning/internal/settings"
)

var (
	ErrNotFound  = errors.New("unknown exercise")
	ErrSubmitted = errors.New("the exercise has a submission")
)

// PublishResult holds exercise ids.
type PublishResult struct {
	Created      []string `json:"created"`
	Updated      []string `json:"updated"`
	Unchanged    []string `json:"unchanged"`
	NotInRequest []string `json:"not_in_request"`
}

// Publish takes the result of exercise.ParseDay, checks it against the stored
// data and returns all problems, old and new. If there are none, it stores the
// day in the same transaction; otherwise it stores nothing.
func (s *Store) Publish(date string, day []exercise.Exercise, problems []exercise.Problem, now time.Time, cfg settings.Settings) (PublishResult, []exercise.Problem, error) {
	res := PublishResult{[]string{}, []string{}, []string{}, []string{}} // JSON [], not null
	tx, err := s.db.Begin()
	if err != nil {
		return res, nil, err
	}
	defer tx.Rollback()

	today := now.In(cfg.Location).Format(time.DateOnly)
	var write []exercise.Exercise
	for _, e := range day {
		fail := func(field, message string) {
			problems = append(problems, exercise.Problem{File: e.ID + ".md", Field: field, Message: message})
		}
		old := exercise.Exercise{ID: e.ID}
		var submitted bool
		err := tx.QueryRow(`SELECT date, title, subject, checkin, minutes, parent_notes, body,
				EXISTS (SELECT 1 FROM submissions WHERE exercise_id = id)
			FROM exercises WHERE id = ?`, e.ID).
			Scan(&old.Date, &old.Title, &old.Subject, &old.Checkin, &old.Minutes, &old.ParentNotes, &old.Body, &submitted)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if date == today && e.Checkin != "" && exercise.TooLate(date, exercise.DueAt(date, e.Checkin, now, cfg), cfg) {
				fail("checkin", "too late for today; use another day")
			}
			res.Created = append(res.Created, e.ID)
			write = append(write, e)
		case err != nil:
			return res, nil, err
		case old.Date != date:
			fail("id", fmt.Sprintf("%q already exists on %s", e.ID, old.Date))
		case old == e:
			res.Unchanged = append(res.Unchanged, e.ID)
		case submitted:
			fail("id", fmt.Sprintf("%q has a submission and can't be changed", e.ID))
		default:
			res.Updated = append(res.Updated, e.ID)
			write = append(write, e)
		}
	}
	if len(problems) > 0 {
		return res, problems, nil
	}

	for _, e := range write {
		if _, err := tx.Exec(`INSERT INTO exercises
				(id, date, title, subject, checkin, minutes, parent_notes, body, first_published_at, updated_at)
			VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?9)
			ON CONFLICT (id) DO UPDATE SET title = ?3, subject = ?4, checkin = ?5, minutes = ?6,
				parent_notes = ?7, body = ?8, updated_at = ?9`,
			e.ID, e.Date, e.Title, e.Subject, e.Checkin, e.Minutes, e.ParentNotes, e.Body, now.Unix()); err != nil {
			return res, nil, err
		}
	}

	rows, err := tx.Query(`SELECT id FROM exercises WHERE date = ? ORDER BY id`, date)
	if err != nil {
		return res, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return res, nil, err
		}
		if !slices.ContainsFunc(day, func(e exercise.Exercise) bool { return e.ID == id }) {
			res.NotInRequest = append(res.NotInRequest, id)
		}
	}
	if err := rows.Err(); err != nil {
		return res, nil, err
	}
	return res, nil, tx.Commit()
}

// DeleteExercise returns ErrNotFound or ErrSubmitted when it deletes nothing.
func (s *Store) DeleteExercise(id string) error {
	res, err := s.db.Exec(`DELETE FROM exercises WHERE id = ?`, id)
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY {
		return ErrSubmitted
	}
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return ErrNotFound
}

// AddSubmission stores the next version, with the question as it is now. It
// stores nothing for an unknown exercise, or if answer equals the latest
// version. One statement does it all, so a double click on Submit adds one version.
func (s *Store) AddSubmission(exerciseID, answer string, now time.Time) error {
	_, err := s.db.Exec(`INSERT INTO submissions (exercise_id, version, answer, question, submitted_at)
		SELECT id, (SELECT coalesce(max(version), 0) + 1 FROM submissions WHERE exercise_id = e.id), ?1, body, ?2
		FROM exercises e WHERE id = ?3 AND ?1 IS NOT
			(SELECT answer FROM submissions WHERE exercise_id = e.id ORDER BY version DESC LIMIT 1)`,
		answer, now.Unix(), exerciseID)
	return err
}

type Submission struct {
	ExerciseID     string
	Date           string // YYYY-MM-DD
	Title          string
	Subject        string
	Checkin        string // HH:MM
	FirstPublished time.Time
	Version        int
	Answer         string
	Question       string
	SubmittedAt    time.Time
}

// Submissions returns every version for exercises dated since or later, ordered
// by date, exercise and version. An empty since returns all.
func (s *Store) Submissions(since string) ([]Submission, error) {
	return s.submissions("e.date >= ?", since)
}

// SubmissionsOn is Submissions for one day.
func (s *Store) SubmissionsOn(date string) ([]Submission, error) {
	return s.submissions("e.date = ?", date)
}

// SubmissionsOf is Submissions for one exercise.
func (s *Store) SubmissionsOf(exerciseID string) ([]Submission, error) {
	return s.submissions("e.id = ?", exerciseID)
}

func (s *Store) submissions(where, arg string) ([]Submission, error) {
	rows, err := s.db.Query(`SELECT e.id, e.date, e.title, e.subject, e.checkin, e.first_published_at,
			s.version, s.answer, s.question, s.submitted_at
		FROM submissions s JOIN exercises e ON e.id = s.exercise_id
		WHERE `+where+` ORDER BY e.date, e.id, s.version`, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var subs []Submission
	for rows.Next() {
		var sub Submission
		var published, submitted int64
		if err := rows.Scan(&sub.ExerciseID, &sub.Date, &sub.Title, &sub.Subject, &sub.Checkin, &published,
			&sub.Version, &sub.Answer, &sub.Question, &submitted); err != nil {
			return nil, err
		}
		sub.FirstPublished, sub.SubmittedAt = time.Unix(published, 0), time.Unix(submitted, 0)
		subs = append(subs, sub)
	}
	return subs, rows.Err()
}
