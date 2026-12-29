package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestAddSubmission(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "efl.db"))
	if err := s.AddSubmission("a", "x", time.Unix(5, 0)); err != nil {
		t.Fatal(err)
	}
	if subs, err := s.Submissions(""); err != nil || len(subs) != 0 {
		t.Fatalf("unknown exercise: got %+v, %v", subs, err)
	}
	exec(t, s, insertExercise)
	if err := s.AddSubmission("a", "one", time.Unix(5, 0)); err != nil {
		t.Fatal(err)
	}
	exec(t, s, `UPDATE exercises SET body = 'B2'`)
	if err := s.AddSubmission("a", "two", time.Unix(6, 0)); err != nil {
		t.Fatal(err)
	}
	if err := s.AddSubmission("a", "two", time.Unix(7, 0)); err != nil {
		t.Fatal(err)
	}
	subs, err := s.Submissions("")
	if err != nil || len(subs) != 2 {
		t.Fatalf("got %+v, %v", subs, err)
	}
	for i, want := range []Submission{
		{Version: 1, Answer: "one", Question: "B", SubmittedAt: time.Unix(5, 0)},
		{Version: 2, Answer: "two", Question: "B2", SubmittedAt: time.Unix(6, 0)},
	} {
		got := subs[i]
		if got.Version != want.Version || got.Answer != want.Answer || got.Question != want.Question || !got.SubmittedAt.Equal(want.SubmittedAt) {
			t.Errorf("version %d: got %+v", i+1, got)
		}
	}
}
