// Command efl validates and publishes exercises, and downloads submissions. Run
// it from the repo root. docs/SPEC.md section 6 describes it.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/f1code/easyfunlearning/internal/exercise"
	"github.com/f1code/easyfunlearning/internal/settings"
	"github.com/f1code/easyfunlearning/internal/store"
)

const usage = `usage, from the repo root:
  go run ./cmd/efl check [DATE]
  go run ./cmd/efl publish DATE
  go run ./cmd/efl remove ID
  go run ./cmd/efl pull [--since DATE]
`

// errReported means the command has printed what is wrong.
var errReported = errors.New("already reported")

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	cmd := parse(args, stderr)
	if cmd == nil {
		fmt.Fprint(stderr, usage)
		return 2
	}
	c, err := newClient(getenv)
	if err == nil {
		err = cmd(c, stdout)
	}
	if err != nil {
		if err != errReported {
			fmt.Fprintln(stderr, err)
		}
		return 1
	}
	return 0
}

// parse returns nil for wrong usage.
func parse(args []string, stderr io.Writer) func(client, io.Writer) error {
	if len(args) == 0 {
		return nil
	}
	name, args := args[0], args[1:]
	switch {
	case name == "check" && len(args) <= 1:
		return func(c client, out io.Writer) error { return check(c, args, out) }
	case name == "publish" && len(args) == 1:
		return func(c client, out io.Writer) error { return publish(c, args[0], out) }
	case name == "remove" && len(args) == 1:
		return func(c client, out io.Writer) error { return remove(c, args[0], out) }
	case name == "pull":
		flags := flag.NewFlagSet("pull", flag.ContinueOnError)
		flags.SetOutput(stderr)
		flags.Usage = func() {} // run prints it
		since := flags.String("since", "", "")
		if flags.Parse(args) != nil || flags.NArg() > 0 {
			return nil
		}
		return func(c client, out io.Writer) error { return pull(c, *since, out) }
	}
	return nil
}

type client struct{ url, token string }

func newClient(getenv func(string) string) (client, error) {
	file, err := os.ReadFile(".env")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return client{}, err
	}
	env := map[string]string{}
	for line := range strings.Lines(string(file)) {
		if line = strings.TrimSpace(line); !strings.HasPrefix(line, "#") {
			name, value, _ := strings.Cut(line, "=")
			env[name] = value
		}
	}
	get := func(name string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return env[name]
	}
	c := client{strings.TrimRight(get("EFL_URL"), "/"), get("EFL_API_TOKEN")}
	if c.url == "" {
		return c, errors.New("EFL_URL is missing: set it in .env")
	}
	if c.token == "" {
		return c, errors.New("EFL_API_TOKEN is missing: set it in .env")
	}
	u, err := url.Parse(c.url)
	if err != nil || u.Host == "" || u.Scheme != "https" &&
		!(u.Scheme == "http" && slices.Contains([]string{"localhost", "127.0.0.1"}, u.Hostname())) {
		return c, errors.New("EFL_URL must start with https:// (http:// only for localhost or 127.0.0.1)")
	}
	return c, nil
}

var httpClient = http.Client{
	Timeout: 30 * time.Second,
	// Go resends the token when https:// redirects to http:// on the same host.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// call returns an error for a status that is not in want.
func (c client) call(method, path string, body []byte, want ...int) (int, []byte, error) {
	fail := func(what any) (int, []byte, error) {
		text := strings.TrimSpace(fmt.Sprintf("%s %s: %v", method, path, what))
		return 0, nil, errors.New(strings.ReplaceAll(text, c.token, "***"))
	}
	req, err := http.NewRequest(method, c.url+path, bytes.NewReader(body))
	if err != nil {
		return fail(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, err := httpClient.Do(req)
	if err != nil {
		return fail(err)
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(res.Body)
	if err != nil {
		return fail(err)
	}
	if !slices.Contains(want, res.StatusCode) {
		return fail(res.Status + "\n" + string(answer))
	}
	return res.StatusCode, answer, nil
}

func check(c client, dates []string, out io.Writer) error {
	_, answer, err := c.call("GET", "/api/today", nil, 200)
	if err != nil {
		return err
	}
	var today struct {
		Settings   settings.Settings
		ServerTime time.Time `json:"server_time"`
		Date       string
	}
	if err := json.Unmarshal(answer, &today); err != nil {
		return fmt.Errorf("GET /api/today: %w", err)
	}
	cfg := today.Settings // no Location: exercise.DueAt and TooLate would panic
	fmt.Fprintf(out, "server: %s %s; check-ins %s; late after %d min; missing after %s\n",
		today.ServerTime.Format("2006-01-02 15:04"), cfg.Timezone, strings.Join(cfg.Checkins, ", "),
		cfg.LateAfterMinutes, cfg.MissingAfter)

	if len(dates) == 0 {
		entries, err := os.ReadDir("exercises")
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		for _, e := range entries {
			if e.IsDir() && e.Name() >= today.Date {
				dates = append(dates, e.Name())
			}
		}
	}
	var failed error
	for _, date := range dates {
		files, err := readDay(date)
		if err != nil {
			fmt.Fprintln(out, err)
			failed = errReported
			continue
		}
		if _, problems := exercise.ParseDay(date, files, cfg.Checkins); len(problems) > 0 {
			printProblems(out, date, problems)
			failed = errReported
			continue
		}
		fmt.Fprintf(out, "%s: %d exercises ok\n", date, len(files))
	}
	return failed
}

func readDay(date string) ([]exercise.File, error) {
	dir := filepath.Join("exercises", date)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var files []exercise.File
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".md" {
			continue
		}
		content, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		files = append(files, exercise.File{Name: e.Name(), Content: string(content)})
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no exercises in exercises/%s", date)
	}
	return files, nil
}

func printProblems(out io.Writer, date string, problems []exercise.Problem) {
	for _, p := range problems {
		line := "exercises/" + date
		if p.File != "" {
			line += "/" + p.File
		}
		if p.Field != "" {
			line += ": " + p.Field
		}
		fmt.Fprintf(out, "%s: %s\n", line, p.Message)
	}
}

func publish(c client, date string, out io.Writer) error {
	files, err := readDay(date)
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]any{"date": date, "files": files})
	if err != nil {
		return err
	}
	status, answer, err := c.call("POST", "/api/publish", body, 200, 422)
	if err != nil {
		return err
	}
	var res struct {
		store.PublishResult
		Problems []exercise.Problem
	}
	if err := json.Unmarshal(answer, &res); err != nil {
		return fmt.Errorf("POST /api/publish: %w", err)
	}
	if status == 422 {
		printProblems(out, date, res.Problems)
		fmt.Fprintln(out, "nothing published")
		return errReported
	}
	for _, l := range []struct {
		label string
		ids   []string
	}{
		{"created", res.Created},
		{"updated", res.Updated},
		{"unchanged", res.Unchanged},
		{"on the server, missing in exercises/" + date, res.NotInRequest},
	} {
		if len(l.ids) > 0 {
			fmt.Fprintf(out, "%s: %s\n", l.label, strings.Join(l.ids, ", "))
		}
	}
	return nil
}

func remove(c client, id string, out io.Writer) error {
	status, _, err := c.call("DELETE", "/api/exercises/"+url.PathEscape(id), nil, 204, 404, 409)
	switch {
	case err != nil:
		return err
	case status == 404:
		return fmt.Errorf("unknown exercise %s", id)
	case status == 409:
		return fmt.Errorf("%s has a submission and can't be removed", id)
	}
	fmt.Fprintf(out, "removed %s\n", id)
	left, err := filepath.Glob(filepath.Join("exercises", "*", id+".md"))
	if err != nil {
		return err
	}
	for _, f := range left {
		fmt.Fprintf(out, "%s still exists: delete it, or the next publish of %s creates the exercise again\n",
			f, filepath.Base(filepath.Dir(f)))
	}
	return nil
}

func pull(c client, since string, out io.Writer) error {
	route := "/api/submissions.zip"
	if since != "" {
		route += "?since=" + url.QueryEscape(since)
	}
	_, answer, err := c.call("GET", route, nil, 200)
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(answer), int64(len(answer)))
	if err != nil {
		return fmt.Errorf("GET %s: %w", route, err)
	}
	if len(zr.File) == 0 {
		fmt.Fprintln(out, "no submissions")
		return nil
	}
	if err := os.MkdirAll("submissions", 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot("submissions") // an entry named ../x fails
	if err != nil {
		return err
	}
	defer root.Close()
	for _, f := range zr.File {
		if err := extract(root, f); err != nil {
			return fmt.Errorf("zip entry %q: %w", f.Name, err)
		}
	}
	fmt.Fprintf(out, "%d files in submissions/\n", len(zr.File))
	return nil
}

func extract(root *os.Root, f *zip.File) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	content, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if err := root.MkdirAll(path.Dir(f.Name), 0o755); err != nil {
		return err
	}
	return root.WriteFile(f.Name, content, 0o644)
}
