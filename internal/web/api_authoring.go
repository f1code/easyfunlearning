package web

import (
	"archive/zip"
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/f1code/easyfunlearning/internal/exercise"
	"github.com/f1code/easyfunlearning/internal/settings"
	"github.com/f1code/easyfunlearning/internal/store"
)

func authoringRoutes(mux *http.ServeMux, cfg settings.Settings, st *store.Store, now func() time.Time) {
	handle := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if !hasToken(r, cfg.APIToken) {
				w.Header().Set("WWW-Authenticate", "Bearer")
				http.Error(w, "missing or wrong API token", http.StatusUnauthorized)
				return
			}
			h(w, r)
		})
	}

	handle("POST /api/publish", func(w http.ResponseWriter, r *http.Request) {
		publish(w, r, cfg, st, now())
	})
	handle("DELETE /api/exercises/{id}", func(w http.ResponseWriter, r *http.Request) {
		switch err := st.DeleteExercise(r.PathValue("id")); {
		case errors.Is(err, store.ErrNotFound):
			http.Error(w, err.Error(), http.StatusNotFound)
		case errors.Is(err, store.ErrSubmitted):
			http.Error(w, err.Error(), http.StatusConflict)
		case err != nil:
			serverError(w, r, err)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	handle("GET /api/submissions.zip", func(w http.ResponseWriter, r *http.Request) {
		since := r.URL.Query().Get("since")
		if _, err := time.Parse(time.DateOnly, since); since != "" && err != nil {
			http.Error(w, "since is not a date in YYYY-MM-DD", http.StatusBadRequest)
			return
		}
		subs, err := st.Submissions(since)
		if err != nil {
			serverError(w, r, err)
			return
		}
		data, err := submissionsZip(subs, cfg)
		if err != nil {
			serverError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Write(data)
	})
}

func hasToken(r *http.Request, token string) bool {
	return subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) == 1
}

func serverError(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

// badRequest answers an error from reading or parsing the request body.
func badRequest(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return
	}
	http.Error(w, "malformed request: "+err.Error(), http.StatusBadRequest)
}

// readJSON answers a bad request itself and then returns false.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	body, err := io.ReadAll(r.Body)
	if err == nil {
		err = json.Unmarshal(body, v)
	}
	if err != nil {
		badRequest(w, err)
	}
	return err == nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func publish(w http.ResponseWriter, r *http.Request, cfg settings.Settings, st *store.Store, now time.Time) {
	var req struct {
		Date  string          `json:"date"`
		Files []exercise.File `json:"files"`
	}
	if !readJSON(w, r, &req) {
		return
	}

	now = now.Truncate(time.Second) // as stored, so the too-late rule sees the due time everyone will see
	day, problems := exercise.ParseDay(req.Date, req.Files, cfg.Checkins)
	_, dateErr := time.Parse(time.DateOnly, req.Date)
	if today := now.In(cfg.Location).Format(time.DateOnly); dateErr == nil && req.Date < today {
		problems = append(problems, exercise.Problem{Field: "date", Message: req.Date + " is before today, " + today})
	}
	res, problems, err := st.Publish(req.Date, day, problems, now, cfg)
	switch {
	case err != nil:
		serverError(w, r, err)
	case len(problems) > 0:
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"problems": problems})
	default:
		writeJSON(w, http.StatusOK, res)
	}
}

// ponytail: builds the zip in memory, so an error can still answer 500; stream
// it if the archive outgrows the server's memory.
func zipFiles(files []exercise.File) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, file := range files {
		f, err := zw.Create(file.Name)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(f, file.Content); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// submissionsZip needs subs in the order of store.Submissions.
func submissionsZip(subs []store.Submission, cfg settings.Settings) ([]byte, error) {
	var files []exercise.File
	var first time.Time
	for i, s := range subs {
		if s.Version == 1 {
			first = s.SubmittedAt
		}
		name := fmt.Sprintf("%s/%s.md", s.Date, s.ExerciseID)
		if i+1 < len(subs) && subs[i+1].ExerciseID == s.ExerciseID {
			name = fmt.Sprintf("%s/%s.v%d.md", s.Date, s.ExerciseID, s.Version)
		}
		data, err := submissionFile(s, first, cfg)
		if err != nil {
			return nil, err
		}
		files = append(files, exercise.File{Name: name, Content: string(data)})
	}
	return zipFiles(files)
}

// submissionFile returns one version as Markdown. first is the time of version 1.
func submissionFile(s store.Submission, first time.Time, cfg settings.Settings) ([]byte, error) {
	due := exercise.DueAt(s.Date, s.Checkin, s.FirstPublished, cfg)
	front, err := yaml.Marshal(struct {
		ID          string          `yaml:"id"`
		Title       string          `yaml:"title"`
		Subject     string          `yaml:"subject"`
		Checkin     string          `yaml:"checkin"`
		Version     int             `yaml:"version"`
		SubmittedAt string          `yaml:"submitted_at"`
		Status      exercise.Status `yaml:"status"`
	}{s.ExerciseID, s.Title, s.Subject, s.Checkin, s.Version,
		s.SubmittedAt.In(cfg.Location).Format(time.RFC3339),
		exercise.StatusOf(s.Date, due, first, s.SubmittedAt, cfg)})
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "---\n%s---\n\n## Question\n\n%s\n\n## Answer\n\n%s\n", front, s.Question, s.Answer), nil
}
