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
	err := e.scan(s.db.QueryRow(`SELECT `+kidColumns+`, parent_notes FROM exercises WHERE id = ?`, id).Scan,
		&e.ParentNotes)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return e, err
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
