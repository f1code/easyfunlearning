package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/f1code/easyfunlearning/internal/exercise"
	"github.com/f1code/easyfunlearning/internal/password"
	"github.com/f1code/easyfunlearning/internal/settings"
	"github.com/f1code/easyfunlearning/internal/store"
)

const (
	sessionCookie = "efl_session"
	sessionAge    = 30 * 24 * time.Hour
	maxLoginDelay = time.Minute
	maxSeenGap    = 10 * time.Minute
)

var (
	loginPage      = page("login.html")
	dayPage        = page("day.html")
	submissionPage = page("submission.html")
)

type loginView struct {
	Problem string
	Wrong   bool // the password was checked, so the field is invalid
}

func adminRoutes(mux *http.ServeMux, cfg settings.Settings, st *store.Store, now func() time.Time) {
	guard := &loginGuard{hash: cfg.AdminHash, now: now}
	mux.HandleFunc("GET /admin/login", func(w http.ResponseWriter, r *http.Request) {
		writePage(w, r, http.StatusOK, loginPage, loginView{})
	})
	mux.HandleFunc("POST /admin/login", func(w http.ResponseWriter, r *http.Request) {
		login(w, r, cfg, guard, now)
	})

	handle := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie(sessionCookie)
			if err != nil || !validSession(c.Value, cfg.SessionKey, now()) {
				http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
				return
			}
			h(w, r)
		})
	}

	handle("GET /admin", func(w http.ResponseWriter, r *http.Request) {
		showDay(w, r, cfg, st, now().In(cfg.Location).Truncate(time.Second))
	})
	handle("GET /admin/e/{id}", func(w http.ResponseWriter, r *http.Request) {
		showSubmission(w, r, cfg, st, now(), nil)
	})
	handle("POST /admin/e/{id}/comment", func(w http.ResponseWriter, r *http.Request) {
		comment(w, r, cfg, st, now())
	})
	handle("GET /admin/e/{id}/download", func(w http.ResponseWriter, r *http.Request) {
		downloadSubmission(w, r, cfg, st)
	})
	handle("GET /admin/submissions.zip", func(w http.ResponseWriter, r *http.Request) {
		downloadZip(w, r, cfg, st)
	})
	handle("POST /admin/logout", func(w http.ResponseWriter, r *http.Request) {
		setSessionCookie(w, "", -1)
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
	})
}

var parentWording = map[exercise.Status]string{
	exercise.OnTime:        "On time",
	exercise.SubmittedLate: "Late",
	exercise.NotDue:        "Not due yet",
	exercise.DueNow:        "Due now",
	exercise.Late:          "Late, not submitted",
	exercise.Missing:       "Missing",
}

// commentLabels holds the comment kinds and the words the kid sees.
var commentLabels = map[string]string{
	store.Nice:  "Nice work",
	store.Again: "Take another look",
}

type dayRow struct {
	kidRow
	store.EventSummary
}

func (r kidRow) ParentStatus() string { return parentWording[r.Status] }

type dayView struct {
	Day                time.Time
	IsToday            bool
	Previous, Next     string // YYYY-MM-DD, or "" for none
	Rows               []dayRow
	Submitted, Missing int
	SeenLines          []string
}

func showDay(w http.ResponseWriter, r *http.Request, cfg settings.Settings, st *store.Store, now time.Time) {
	today := now.Format(time.DateOnly)
	date, day, ok := queryDay(w, r, today)
	if !ok {
		return
	}
	view := dayView{Day: day, IsToday: date == today}
	exercises, err := st.KidExercises(date)
	if err != nil {
		serverError(w, r, err)
		return
	}
	events, err := st.EventSummaries(date)
	if err != nil {
		serverError(w, r, err)
		return
	}
	if view.Previous, view.Next, err = st.NeighbourDays(date); err != nil {
		serverError(w, r, err)
		return
	}
	for _, e := range exercises {
		row := dayRow{newKidRow(e, now, cfg), events[e.ID]}
		row.FirstReminded = row.FirstReminded.In(cfg.Location)
		view.Rows = append(view.Rows, row)
		if row.Done() {
			view.Submitted++
		}
		if row.Status == exercise.Missing {
			view.Missing++
		}
	}
	if date <= today {
		seen, err := st.SeenTimes(dayStart(day, cfg.Location), dayStart(day.AddDate(0, 0, 1), cfg.Location))
		if err != nil {
			serverError(w, r, err)
			return
		}
		view.SeenLines = seenLines(seen, now, view.IsToday)
	}
	writePage(w, r, http.StatusOK, dayPage, view)
}

// queryDay reads ?date=, or takes today without one. It answers a malformed date
// itself and then returns false.
func queryDay(w http.ResponseWriter, r *http.Request, today string) (date string, day time.Time, ok bool) {
	date = today
	if q := r.URL.Query(); q.Has("date") {
		date = q.Get("date")
	}
	day, ok = parseDay(w, date)
	return date, day, ok
}

// parseDay answers a malformed date itself and then returns false.
func parseDay(w http.ResponseWriter, date string) (time.Time, bool) {
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		http.Error(w, "date is not a date in YYYY-MM-DD", http.StatusBadRequest)
	}
	return day, err == nil
}

type submissionView struct {
	kidRow
	ParentNotes string
	Versions    []store.Version // latest first
	Problem     string
	Blank       bool // the comment misses its text, so the field is invalid
	CommentText string
}

// unsent is a form the server refused: a blank comment, or a version that isn't the latest.
type unsent struct {
	version int
	text    string
}

// adminExercise answers an error itself and then returns false.
func adminExercise(w http.ResponseWriter, r *http.Request, st *store.Store) (store.AdminExercise, bool) {
	e, err := st.AdminExercise(r.PathValue("id"))
	switch {
	case errors.Is(err, store.ErrNotFound):
		http.NotFound(w, r)
	case err != nil:
		serverError(w, r, err)
	}
	return e, err == nil
}

func showSubmission(w http.ResponseWriter, r *http.Request, cfg settings.Settings, st *store.Store, now time.Time,
	refused *unsent) {
	e, ok := adminExercise(w, r, st)
	if !ok {
		return
	}
	versions, err := localVersions(st, e.ID, cfg.Location)
	if err != nil {
		serverError(w, r, err)
		return
	}
	view := submissionView{kidRow: newKidRow(e.KidExercise, now, cfg), ParentNotes: e.ParentNotes, Versions: versions}
	code := http.StatusOK
	if len(versions) > 0 && versions[0].Comment != nil {
		view.CommentText = versions[0].Comment.Text
	}
	if refused != nil {
		view.CommentText = refused.text
		if len(versions) == 0 || versions[0].Number != refused.version {
			code = http.StatusConflict
			view.Problem = "Nothing changed: your kid submitted a newer answer, shown here. Send the comment again if it still fits."
		} else {
			code, view.Blank = http.StatusUnprocessableEntity, true
			view.Problem = "Write what to look at, then send."
		}
	}
	writePage(w, r, code, submissionPage, view)
}

// comment stores or removes the parent's comment on the version the form showed.
func comment(w http.ResponseWriter, r *http.Request, cfg settings.Settings, st *store.Store, now time.Time) {
	if err := r.ParseForm(); err != nil {
		badRequest(w, err)
		return
	}
	e, ok := adminExercise(w, r, st)
	if !ok {
		return
	}
	version, err := strconv.Atoi(r.PostForm.Get("version"))
	if err != nil {
		http.Error(w, "version is not a number", http.StatusBadRequest)
		return
	}
	kind := r.PostForm.Get("kind")
	text := strings.ReplaceAll(r.PostForm.Get("text"), "\r\n", "\n") // browsers send CRLF
	if strings.TrimSpace(text) == "" {
		text = ""
	}
	done := false
	switch {
	case kind == "remove":
		done, err = st.RemoveComment(e.ID, version)
	case commentLabels[kind] == "":
		http.Error(w, "kind is not nice, again or remove", http.StatusBadRequest)
		return
	case kind == store.Nice || text != "":
		done, err = st.SetComment(e.ID, version, kind, text, now)
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	if !done {
		showSubmission(w, r, cfg, st, now, &unsent{version, text})
		return
	}
	http.Redirect(w, r, "/admin?date="+e.Date, http.StatusSeeOther)
}

func downloadSubmission(w http.ResponseWriter, r *http.Request, cfg settings.Settings, st *store.Store) {
	subs, err := st.SubmissionsOf(r.PathValue("id"))
	if err != nil {
		serverError(w, r, err)
		return
	}
	if len(subs) == 0 {
		http.NotFound(w, r)
		return
	}
	latest := subs[len(subs)-1]
	data, err := submissionFile(latest, subs[0].SubmittedAt, cfg)
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeAttachment(w, "text/markdown; charset=utf-8", latest.ExerciseID+".md", data)
}

func downloadZip(w http.ResponseWriter, r *http.Request, cfg settings.Settings, st *store.Store) {
	var subs []store.Submission
	var err error
	name := "submissions.zip"
	if q := r.URL.Query(); q.Has("date") {
		date := q.Get("date")
		if _, ok := parseDay(w, date); !ok {
			return
		}
		name = "submissions-" + date + ".zip"
		subs, err = st.SubmissionsOn(date)
	} else {
		subs, err = st.Submissions("")
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	data, err := submissionsZip(subs, cfg)
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeAttachment(w, "application/zip", name, data)
}

// writeAttachment needs a name without quotes or control characters.
func writeAttachment(w http.ResponseWriter, contentType, name string, data []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	w.Write(data)
}

func dayStart(day time.Time, loc *time.Location) time.Time {
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	// Some zones, America/Santiago among them, skip midnight when DST starts;
	// time.Date then may answer 23:00 the day before.
	if start.Day() != day.Day() {
		start = start.Add(time.Hour)
	}
	return start
}

func seenLines(seen []time.Time, now time.Time, isToday bool) []string {
	if len(seen) == 0 {
		return []string{"The reminder app was not seen this day."}
	}
	const why = ": closed, or the computer was off."
	hhmm := func(t time.Time) string { return t.In(now.Location()).Format("15:04") }
	last := seen[len(seen)-1]
	lines := []string{"First seen at " + hhmm(seen[0]) + ", last seen at " + hhmm(last) + "."}
	for i, t := range seen[1:] {
		if t.Sub(seen[i]) > maxSeenGap {
			lines = append(lines, "Not seen from "+hhmm(seen[i])+" to "+hhmm(t)+why)
		}
	}
	if isToday && now.Sub(last) > maxSeenGap {
		lines = append(lines, "Not seen since "+hhmm(last)+why)
	}
	return lines
}

func login(w http.ResponseWriter, r *http.Request, cfg settings.Settings, guard *loginGuard, now func() time.Time) {
	// Before the guard's lock, so that a slow upload can't hold it.
	if err := r.ParseForm(); err != nil {
		badRequest(w, err)
		return
	}
	ok, wait, err := guard.try(r.PostForm.Get("password"))
	switch {
	case err != nil:
		serverError(w, r, err)
	case wait > 0:
		seconds := strconv.Itoa(int(math.Ceil(wait.Seconds())))
		w.Header().Set("Retry-After", seconds)
		writePage(w, r, http.StatusTooManyRequests, loginPage,
			loginView{Problem: "Too many wrong passwords. Try again in " + seconds + " seconds."})
	case !ok:
		writePage(w, r, http.StatusUnauthorized, loginPage, loginView{"Wrong password.", true})
	default:
		setSessionCookie(w, newSession(cfg.SessionKey, now().Add(sessionAge)), int(sessionAge.Seconds()))
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
	}
}

// loginGuard slows down wrong passwords for everyone at once: behind Dokku's
// proxy the client address says nothing.
type loginGuard struct {
	hash password.Hash
	now  func() time.Time

	mu    sync.Mutex // held during the check too, so parallel requests can't each get a try
	delay time.Duration
	until time.Time
}

// try returns how long logins stay refused, without checking pw, if they are.
func (g *loginGuard) try(pw string) (ok bool, wait time.Duration, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if wait := g.until.Sub(g.now()); wait > 0 {
		return false, wait, nil
	}
	ok, err = g.hash.Verify(pw)
	switch {
	case err != nil:
	case ok:
		g.delay = 0
	default:
		g.delay = min(max(time.Second, 2*g.delay), maxLoginDelay)
		g.until = g.now().Add(g.delay)
	}
	return ok, 0, err
}

func setSessionCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/admin", MaxAge: maxAge,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
}

func newSession(key string, expiry time.Time) string {
	exp := strconv.FormatInt(expiry.Unix(), 10)
	return exp + "." + sign(key, exp)
}

func validSession(value, key string, now time.Time) bool {
	exp, sig, _ := strings.Cut(value, ".")
	if !hmac.Equal([]byte(sig), []byte(sign(key, exp))) {
		return false
	}
	seconds, err := strconv.ParseInt(exp, 10, 64)
	return err == nil && time.Unix(seconds, 0).After(now)
}

func sign(key, message string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(message))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
