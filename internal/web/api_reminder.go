package web

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/f1code/easyfunlearning/internal/exercise"
	"github.com/f1code/easyfunlearning/internal/settings"
	"github.com/f1code/easyfunlearning/internal/store"
)

func reminderRoutes(mux *http.ServeMux, cfg settings.Settings, st *store.Store, now func() time.Time) {
	mux.HandleFunc("GET /api/today", func(w http.ResponseWriter, r *http.Request) {
		apiToday(w, r, cfg, st, now().In(cfg.Location).Truncate(time.Second))
	})
	mux.HandleFunc("POST /api/events", func(w http.ResponseWriter, r *http.Request) {
		addEvents(w, r, st, now().In(cfg.Location))
	})
}

type todayExercise struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Subject     string          `json:"subject"`
	Checkin     string          `json:"checkin"`
	Minutes     int             `json:"minutes"`
	Status      exercise.Status `json:"status"`
	DueAt       time.Time       `json:"due_at"`
	SubmittedAt *time.Time      `json:"submitted_at"` // first submission
	Question    string          `json:"question"`
}

type todayComment struct {
	ExerciseID string    `json:"exercise_id"`
	Title      string    `json:"title"`
	Subject    string    `json:"subject"`
	Kind       string    `json:"kind"`
	Label      string    `json:"label"`
	SentAt     time.Time `json:"sent_at"`
}

func apiToday(w http.ResponseWriter, r *http.Request, cfg settings.Settings, st *store.Store, now time.Time) {
	// efl sends the token, the reminder never has it.
	if !hasToken(r, cfg.APIToken) {
		if err := st.AddSeen(now); err != nil {
			serverError(w, r, err)
			return
		}
	}
	date := now.Format(time.DateOnly)
	open, err := st.OpenToKid(date, dayStart(now, cfg.Location))
	if err != nil {
		serverError(w, r, err)
		return
	}
	exercises, comments := []todayExercise{}, []todayComment{} // JSON [], not null
	for _, e := range open {
		if c := e.Comment; c != nil && (c.Kind == store.Again || !c.Seen) {
			comments = append(comments, todayComment{
				ExerciseID: e.ID, Title: e.Title, Subject: e.Subject,
				Kind: c.Kind, Label: commentLabels[c.Kind], SentAt: c.SentAt.In(cfg.Location),
			})
		}
		if e.Date != date {
			continue
		}
		row := newKidRow(e, now, cfg)
		t := todayExercise{
			ID: e.ID, Title: e.Title, Subject: e.Subject, Checkin: e.Checkin, Minutes: e.Minutes,
			Status: row.Status, DueAt: row.Due, Question: e.Body,
		}
		if row.Done() {
			t.SubmittedAt = &row.FirstSubmittedAt
		}
		exercises = append(exercises, t)
	}
	slices.SortStableFunc(exercises, func(a, b todayExercise) int { return a.DueAt.Compare(b.DueAt) })
	writeJSON(w, http.StatusOK, struct {
		Settings   settings.Settings `json:"settings"`
		ServerTime time.Time         `json:"server_time"`
		Date       string            `json:"date"`
		Exercises  []todayExercise   `json:"exercises"`
		Comments   []todayComment    `json:"comments"`
	}{cfg, now, date, exercises, comments})
}

func addEvents(w http.ResponseWriter, r *http.Request, st *store.Store, now time.Time) {
	var req struct {
		Kind        string   `json:"kind"`
		ExerciseIDs []string `json:"exercise_ids"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if !slices.Contains([]string{"reminded", "snoozed", "started"}, req.Kind) {
		http.Error(w, "kind is not reminded, snoozed or started", http.StatusBadRequest)
		return
	}
	if len(req.ExerciseIDs) == 0 {
		http.Error(w, "exercise_ids is empty", http.StatusBadRequest)
		return
	}
	switch err := st.AddEvents(req.Kind, req.ExerciseIDs, now.Format(time.DateOnly), now); {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case err != nil:
		serverError(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
