package store

import (
	"database/sql"
	"errors"
	"time"
)

// AdminExercise holds the parent notes: only pages behind the admin session may use it.
type AdminExercise struct {
	KidExercise
	ParentNotes string
}

// AdminExercise returns ErrNotFound for an unknown id.
func (s *Store) AdminExercise(id string) (AdminExercise, error) {
	var e AdminExercise
	err := e.scan(s.db.QueryRow(`SELECT `+kidColumns+`, parent_notes FROM `+kidFrom+` WHERE id = ?`, id).Scan,
		&e.ParentNotes)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return e, err
}

// SetComment replaces any comment on that version and counts as unseen. It stores
// nothing and returns false if version is not the latest.
func (s *Store) SetComment(exerciseID string, version int, kind, text string, now time.Time) (bool, error) {
	res, err := s.db.Exec(`INSERT INTO comments (exercise_id, version, kind, text, sent_at)
		SELECT ?1, ?2, ?3, ?4, ?5 WHERE ?2 = (SELECT max(version) FROM submissions WHERE exercise_id = ?1)
		ON CONFLICT DO UPDATE SET kind = excluded.kind, text = excluded.text, sent_at = excluded.sent_at, seen_at = NULL`,
		exerciseID, version, kind, text, now.Unix())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RemoveComment removes nothing and returns false if version is not the latest. It
// returns true without a comment too, so that a double click does no harm.
func (s *Store) RemoveComment(exerciseID string, version int) (latest bool, err error) {
	err = s.db.QueryRow(`SELECT ? IS (SELECT max(version) FROM submissions WHERE exercise_id = ?)`,
		version, exerciseID).Scan(&latest)
	if err != nil || !latest {
		return false, err
	}
	_, err = s.db.Exec(`DELETE FROM comments WHERE exercise_id = ? AND version = ?`, exerciseID, version)
	return err == nil, err
}

// EventSummary is what the reminder reported for one exercise.
type EventSummary struct {
	FirstReminded time.Time // zero without a reminder
	Snoozed       int
}

// EventSummaries returns the summaries of one day by exercise id. An exercise
// without events has none.
func (s *Store) EventSummaries(date string) (map[string]EventSummary, error) {
	rows, err := s.db.Query(`SELECT exercise_id,
			coalesce(min(at) FILTER (WHERE kind = 'reminded'), 0),
			count(*) FILTER (WHERE kind = 'snoozed')
		FROM events JOIN exercises ON id = exercise_id
		WHERE date = ? GROUP BY exercise_id`, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	summaries := map[string]EventSummary{}
	for rows.Next() {
		var id string
		var reminded int64
		var e EventSummary
		if err := rows.Scan(&id, &reminded, &e.Snoozed); err != nil {
			return nil, err
		}
		if reminded != 0 {
			e.FirstReminded = time.Unix(reminded, 0)
		}
		summaries[id] = e
	}
	return summaries, rows.Err()
}

// SeenTimes returns when the reminder app contacted the server, from start up to
// but not including end, in order.
func (s *Store) SeenTimes(start, end time.Time) ([]time.Time, error) {
	rows, err := s.db.Query(`SELECT at FROM checkins_seen WHERE at >= ? AND at < ? ORDER BY at`,
		start.Unix(), end.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var times []time.Time
	for rows.Next() {
		var at int64
		if err := rows.Scan(&at); err != nil {
			return nil, err
		}
		times = append(times, time.Unix(at, 0))
	}
	return times, rows.Err()
}

// NeighbourDays returns the nearest dates with exercises before and after date,
// "" where there is none.
func (s *Store) NeighbourDays(date string) (previous, next string, err error) {
	err = s.db.QueryRow(`SELECT
			coalesce((SELECT max(date) FROM exercises WHERE date < ?), ''),
			coalesce((SELECT min(date) FROM exercises WHERE date > ?), '')`, date, date).Scan(&previous, &next)
	return previous, next, err
}
