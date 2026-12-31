// Package store keeps exercises, submissions and reminder events in SQLite.
package store

import (
	"database/sql"
	"fmt"
	"net/url"

	_ "modernc.org/sqlite"
)

// Times are Unix seconds, UTC. STRICT rejects []byte and time.Time: bind only
// string and int64.
//
// ponytail: IF NOT EXISTS never alters a table; the first schema change needs
// migrations keyed on PRAGMA user_version.
const schema = `
CREATE TABLE IF NOT EXISTS exercises (
	id                 TEXT    NOT NULL PRIMARY KEY,
	date               TEXT    NOT NULL, -- YYYY-MM-DD
	title              TEXT    NOT NULL,
	subject            TEXT    NOT NULL,
	checkin            TEXT    NOT NULL, -- HH:MM
	minutes            INTEGER NOT NULL,
	parent_notes       TEXT    NOT NULL DEFAULT '', -- never on a kid page or in an open API response
	body               TEXT    NOT NULL,
	first_published_at INTEGER NOT NULL,
	updated_at         INTEGER NOT NULL
) STRICT;

-- No cascade: an exercise with submissions can't be removed.
CREATE TABLE IF NOT EXISTS submissions (
	exercise_id  TEXT    NOT NULL REFERENCES exercises(id),
	version      INTEGER NOT NULL,
	answer       TEXT    NOT NULL,
	question     TEXT    NOT NULL, -- the exercise body at submit time
	submitted_at INTEGER NOT NULL,
	PRIMARY KEY (exercise_id, version)
) STRICT;

-- The parent's comment on one version of an answer.
CREATE TABLE IF NOT EXISTS comments (
	exercise_id TEXT    NOT NULL,
	version     INTEGER NOT NULL,
	kind        TEXT    NOT NULL CHECK (kind IN ('nice', 'again')),
	text        TEXT    NOT NULL,
	sent_at     INTEGER NOT NULL,
	seen_at     INTEGER, -- when the kid's page first showed it
	PRIMARY KEY (exercise_id, version),
	FOREIGN KEY (exercise_id, version) REFERENCES submissions(exercise_id, version)
) STRICT;

CREATE TABLE IF NOT EXISTS events (
	exercise_id TEXT    NOT NULL REFERENCES exercises(id) ON DELETE CASCADE,
	kind        TEXT    NOT NULL CHECK (kind IN ('reminded', 'snoozed', 'started')),
	at          INTEGER NOT NULL
) STRICT;

CREATE TABLE IF NOT EXISTS checkins_seen (
	at INTEGER NOT NULL
) STRICT;
`

type Store struct {
	db *sql.DB
}

// Open fails if the directory is missing: that means the storage mount is
// absent, and creating it would lose the data at the next deploy.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(path)+
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate")
	if err != nil {
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	return &Store{db}, nil
}
