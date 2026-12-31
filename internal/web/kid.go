package web

import (
	"bytes"
	"cmp"
	"embed"
	"html/template"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/f1code/easyfunlearning/internal/exercise"
	"github.com/f1code/easyfunlearning/internal/render"
	"github.com/f1code/easyfunlearning/internal/settings"
	"github.com/f1code/easyfunlearning/internal/store"
	"github.com/f1code/easyfunlearning/reminder"
)

// Two variables, so that /static/ can't reach the templates.
var (
	//go:embed static
	static embed.FS
	//go:embed templates
	templates embed.FS
)

var (
	todayPage    = page("today.html")
	exercisePage = page("exercise.html")
)

const reminderName = "easyfunlearning-reminder"

func reminderZip() ([]byte, error) {
	entries, err := reminder.Files.ReadDir(".")
	if err != nil {
		return nil, err
	}
	var files []exercise.File
	for _, entry := range entries {
		data, err := reminder.Files.ReadFile(entry.Name())
		if err != nil {
			return nil, err
		}
		files = append(files, exercise.File{Name: reminderName + "/" + entry.Name(), Content: string(data)})
	}
	return zipFiles(files)
}

func page(name string) *template.Template {
	return template.Must(template.New("layout.html").
		Funcs(template.FuncMap{"markdown": render.HTML}).
		ParseFS(templates, "templates/layout.html", "templates/"+name))
}

func kidRoutes(mux *http.ServeMux, cfg settings.Settings, st *store.Store, now func() time.Time) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		showToday(w, r, cfg, st, now().In(cfg.Location))
	})
	mux.HandleFunc("GET /e/{id}", func(w http.ResponseWriter, r *http.Request) {
		now := now().In(cfg.Location)
		if e, ok := todaysExercise(w, r, st, now); ok {
			showExercise(w, r, cfg, st, now, e, http.StatusOK, "")
		}
	})
	mux.HandleFunc("POST /e/{id}", func(w http.ResponseWriter, r *http.Request) {
		submit(w, r, cfg, st, now().In(cfg.Location))
	})
	mux.HandleFunc("GET /reminder.zip", func(w http.ResponseWriter, r *http.Request) {
		data, err := reminderZip()
		if err != nil {
			serverError(w, r, err)
			return
		}
		writeAttachment(w, "application/zip", reminderName+".zip", data)
	})
	mux.HandleFunc("POST /preview", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			badRequest(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, string(render.HTML(string(body))))
	})
	mux.Handle("GET /static/", http.FileServerFS(static))
}

// kidRow is an exercise as the kid sees it at one moment.
type kidRow struct {
	store.KidExercise
	Status           exercise.Status
	Due              time.Time
	LateAt           time.Time
	FirstSubmittedAt time.Time // in the site's timezone
	LastSubmittedAt  time.Time // in the site's timezone
}

func newKidRow(e store.KidExercise, now time.Time, cfg settings.Settings) kidRow {
	due := exercise.DueAt(e.Date, e.Checkin, e.FirstPublished, cfg)
	return kidRow{
		KidExercise:      e,
		Status:           exercise.StatusOf(e.Date, due, e.FirstSubmitted, now, cfg),
		Due:              due.In(cfg.Location),
		LateAt:           exercise.LateAt(due, cfg).In(cfg.Location),
		FirstSubmittedAt: e.FirstSubmitted.In(cfg.Location),
		LastSubmittedAt:  e.LastSubmitted.In(cfg.Location),
	}
}

func (r kidRow) Done() bool     { return !r.FirstSubmitted.IsZero() }
func (r kidRow) Upcoming() bool { return r.Status == exercise.NotDue }
func (r kidRow) DueNow() bool   { return r.Status == exercise.DueNow }

func (r kidRow) group() int {
	switch {
	case r.Done():
		return 2
	case r.Upcoming():
		return 1
	}
	return 0
}

func showToday(w http.ResponseWriter, r *http.Request, cfg settings.Settings, st *store.Store, now time.Time) {
	day, err := st.KidExercises(now.Format(time.DateOnly))
	if err != nil {
		serverError(w, r, err)
		return
	}
	var rows []kidRow
	done, minutesLeft := 0, 0
	for _, e := range day {
		row := newKidRow(e, now, cfg)
		rows = append(rows, row)
		if row.Done() {
			done++
		} else {
			minutesLeft += e.Minutes
		}
	}
	// Stable: the store's check-in order holds for done work and breaks ties.
	slices.SortStableFunc(rows, func(a, b kidRow) int {
		if c := cmp.Compare(a.group(), b.group()); c != 0 || a.Done() {
			return c
		}
		return a.Due.Compare(b.Due)
	})
	writePage(w, r, http.StatusOK, todayPage, map[string]any{
		"Now": now, "Rows": rows, "Done": done, "MinutesLeft": minutesLeft,
	})
}

// todaysExercise answers 404 itself, the same for an exercise of another day as
// for an unknown id.
func todaysExercise(w http.ResponseWriter, r *http.Request, st *store.Store, now time.Time) (store.KidExercise, bool) {
	day, err := st.KidExercises(now.Format(time.DateOnly))
	if err != nil {
		serverError(w, r, err)
		return store.KidExercise{}, false
	}
	for _, e := range day {
		if e.ID == r.PathValue("id") {
			return e, true
		}
	}
	http.NotFound(w, r)
	return store.KidExercise{}, false
}

func showExercise(w http.ResponseWriter, r *http.Request, cfg settings.Settings, st *store.Store, now time.Time,
	e store.KidExercise, code int, problem string) {
	versions, err := localVersions(st, e.ID, cfg.Location)
	if err != nil {
		serverError(w, r, err)
		return
	}
	data := map[string]any{"Exercise": newKidRow(e, now, cfg), "Problem": problem, "Answer": ""}
	if len(versions) > 0 {
		data["Answer"], data["Earlier"] = versions[0].Answer, versions[1:]
	}
	writePage(w, r, code, exercisePage, data)
}

// localVersions is store.Versions with times in loc.
func localVersions(st *store.Store, id string, loc *time.Location) ([]store.Version, error) {
	versions, err := st.Versions(id)
	for i := range versions {
		versions[i].SubmittedAt = versions[i].SubmittedAt.In(loc)
	}
	return versions, err
}

func submit(w http.ResponseWriter, r *http.Request, cfg settings.Settings, st *store.Store, now time.Time) {
	e, ok := todaysExercise(w, r, st, now)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		badRequest(w, err)
		return
	}
	answer := strings.ReplaceAll(r.PostForm.Get("answer"), "\r\n", "\n") // browsers send CRLF
	if strings.TrimSpace(answer) == "" {
		showExercise(w, r, cfg, st, now, e, http.StatusUnprocessableEntity, "Write an answer first, then submit.")
		return
	}
	if err := st.AddSubmission(e.ID, answer, now); err != nil {
		serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/e/"+e.ID, http.StatusSeeOther)
}

func writePage(w http.ResponseWriter, r *http.Request, code int, t *template.Template, data any) {
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	w.Write(buf.Bytes())
}
