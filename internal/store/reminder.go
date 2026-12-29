package store

import (
	"slices"
	"time"
)

// AddSeen records that the reminder app contacted the server.
func (s *Store) AddSeen(now time.Time) error {
	_, err := s.db.Exec(`INSERT INTO checkins_seen (at) VALUES (?)`, now.Unix())
	return err
}

// AddEvents stores one event per distinct id. It stores nothing and returns ErrNotFound
// if any id is unknown or not dated date.
func (s *Store) AddEvents(kind string, ids []string, date string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range slices.Compact(slices.Sorted(slices.Values(ids))) {
		res, err := tx.Exec(`INSERT INTO events (exercise_id, kind, at)
			SELECT id, ?, ? FROM exercises WHERE id = ? AND date = ?`, kind, now.Unix(), id, date)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
	}
	return tx.Commit()
}
