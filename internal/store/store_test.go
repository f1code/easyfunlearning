package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func open(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.db.Close() })
	return s
}

func exec(t *testing.T, s *Store, query string) {
	t.Helper()
	if _, err := s.db.Exec(query); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, s *Store, table string) (n int) {
	t.Helper()
	if err := s.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

const insertExercise = `INSERT INTO exercises
	(id, date, title, subject, checkin, minutes, body, first_published_at, updated_at)
	VALUES ('a', '2026-12-29', 'T', 'S', '10:00', 15, 'B', 1, 1)`

func TestSecondOpenKeepsData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "50%41 ?#.db") // characters a file: URI treats specially
	s := open(t, path)
	for _, table := range []string{"exercises", "submissions", "comments", "events", "checkins_seen"} {
		if n := count(t, s, table); n != 0 {
			t.Errorf("%s: %d rows in a new database", table, n)
		}
	}
	exec(t, s, insertExercise)
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
	if n := count(t, open(t, path), "exercises"); n != 1 {
		t.Errorf("%d exercises after reopening, want 1", n)
	}
}

func TestMissingDirectory(t *testing.T) {
	if s, err := Open(filepath.Join(t.TempDir(), "absent", "efl.db")); err == nil {
		s.db.Close()
		t.Error("opened a database in a missing directory")
	}
}

func TestDeleteExercise(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "efl.db"))
	exec(t, s, insertExercise)
	exec(t, s, `INSERT INTO events VALUES ('a', 'reminded', 2)`)
	exec(t, s, `INSERT INTO submissions VALUES ('a', 1, 'A', 'B', 3)`)

	_, err := s.db.Exec(`DELETE FROM exercises`)
	if err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
		t.Errorf("deleting an exercise with a submission: got %v", err)
	}

	exec(t, s, `DELETE FROM submissions`)
	exec(t, s, `DELETE FROM exercises`)
	if n := count(t, s, "events"); n != 0 {
		t.Errorf("%d events left after deleting their exercise", n)
	}
}

// SQLite ignores a misspelled pragma without an error.
func TestPragmas(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "efl.db"))
	for pragma, want := range map[string]string{"journal_mode": "wal", "busy_timeout": "5000"} {
		var got string
		if err := s.db.QueryRow("PRAGMA " + pragma).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s = %s, want %s", pragma, got, want)
		}
	}
}
