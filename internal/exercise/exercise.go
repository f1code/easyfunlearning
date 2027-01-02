// Package exercise holds the exercise file format and the status rules.
package exercise

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/f1code/easyfunlearning/internal/settings"
)

type Exercise struct {
	ID          string
	Date        string // YYYY-MM-DD
	Title       string
	Subject     string
	Checkin     string // HH:MM
	Minutes     int
	ParentNotes string // never on a kid page or in an open API response
	Body        string
}

type File struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// Problem leaves File empty for the day's date, and Field empty when the front
// matter as a whole can't be read.
type Problem struct {
	File    string `json:"file"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Nodes, because a yaml.v3 type error doesn't name the field, and because
// yaml.v3 decodes 15.5 and 015 into an int without error.
type frontMatter struct {
	ID          yaml.Node `yaml:"id"`
	Title       yaml.Node `yaml:"title"`
	Subject     yaml.Node `yaml:"subject"`
	Checkin     yaml.Node `yaml:"checkin"`
	Minutes     yaml.Node `yaml:"minutes"`
	ParentNotes yaml.Node `yaml:"parent_notes"`
}

var (
	idPattern      = regexp.MustCompile(`^[a-z0-9-]+$`)
	minutesPattern = regexp.MustCompile(`^[1-9][0-9]*$`)
	unknownField   = regexp.MustCompile(`(?s)^line \d+: field (.*) not found in type `)
)

// ParseDay returns every problem of the day, and the exercises whose id has no
// problem, so that publish can check them against stored data. Store them only if
// there is no problem: a field with a problem may be blank. A bad date returns no
// exercise.
func ParseDay(date string, files []File, cfg settings.Settings) (exercises []Exercise, problems []Problem) {
	_, dateErr := time.Parse(time.DateOnly, date)
	if dateErr != nil {
		problems = append(problems, Problem{"", "date", fmt.Sprintf("%q is not a date in YYYY-MM-DD", date)})
	}
	usedBy := map[string]string{} // id to file name
	for _, f := range files {
		e, found := parseFile(f, cfg)
		if e.ID != "" {
			if first, ok := usedBy[e.ID]; ok {
				found = append(found, Problem{f.Name, "id", fmt.Sprintf("%q is already used by %s", e.ID, first)})
			} else {
				usedBy[e.ID] = f.Name
			}
		}
		problems = append(problems, found...)
		if dateErr == nil && e.ID != "" && !slices.ContainsFunc(found, func(p Problem) bool { return p.Field == "id" }) {
			e.Date = date
			exercises = append(exercises, e)
		}
	}
	return exercises, problems
}

func parseFile(f File, cfg settings.Settings) (e Exercise, problems []Problem) {
	fail := func(field, format string, args ...any) {
		problems = append(problems, Problem{f.Name, field, fmt.Sprintf(format, args...)})
	}

	content := strings.ReplaceAll(f.Content, "\r\n", "\n")
	rest, ok := strings.CutPrefix(content, "---\n")
	if !ok {
		fail("", "the first line must be ---")
		return e, problems
	}
	// The added newlines match a --- on the first or last line. The leading one
	// also makes yaml.v3 report the file's line numbers.
	front, body, ok := strings.Cut("\n"+rest+"\n", "\n---\n")
	if !ok {
		fail("", "no line --- ends the front matter")
		return e, problems
	}
	e.Body = strings.TrimSuffix(body, "\n")
	if strings.TrimSpace(e.Body) == "" {
		fail("body", "the question must not be blank")
	}

	fm, ok := decodeFrontMatter(front, fail)
	if !ok {
		return e, problems
	}

	text := func(field string, n yaml.Node, required bool) string {
		var s string
		if err := n.Decode(&s); err != nil {
			fail(field, "must be text")
			return ""
		}
		if required && strings.TrimSpace(s) == "" {
			fail(field, "required")
			return ""
		}
		return s
	}

	e.ID = text("id", fm.ID, true)
	if e.ID != "" {
		if !idPattern.MatchString(e.ID) {
			fail("id", "%q may hold only lowercase letters, digits and hyphens", e.ID)
		} else if f.Name != e.ID+".md" {
			fail("id", "the file must be named %s.md", e.ID)
		}
	}
	e.Title = text("title", fm.Title, true)
	e.Subject = text("subject", fm.Subject, true)
	e.Checkin = text("checkin", fm.Checkin, true)
	if e.Checkin != "" {
		if err := cfg.ValidateCheckin(e.Checkin); err != nil {
			fail("checkin", "%v", err)
			e.Checkin = "" // DueAt panics on a malformed one
		}
	}
	if n := fm.Minutes; n.ShortTag() == "!!null" {
		fail("minutes", "required")
	} else {
		var err error
		e.Minutes, err = strconv.Atoi(n.Value)
		if err != nil || n.ShortTag() != "!!int" || !minutesPattern.MatchString(n.Value) {
			fail("minutes", "must be a whole number, 1 or more, without quotes")
		}
	}
	e.ParentNotes = text("parent_notes", fm.ParentNotes, false)
	return e, problems
}

// decodeFrontMatter returns false when the front matter as a whole can't be
// read. It keeps the fields when the only problem is an unknown one.
func decodeFrontMatter(front string, fail func(field, format string, args ...any)) (fm frontMatter, ok bool) {
	dec := yaml.NewDecoder(strings.NewReader(front + "\n")) // Cut took the newline that ends a block scalar
	dec.KnownFields(true)
	err := dec.Decode(&fm)
	var typeErr *yaml.TypeError
	switch {
	case errors.As(err, &typeErr):
		readable := true
		for _, msg := range typeErr.Errors {
			if m := unknownField.FindStringSubmatch(msg); m != nil {
				fail(m[1], "unknown field")
			} else {
				fail("", "%s", msg)
				readable = false
			}
		}
		if !readable { // fm is empty: every field would read as missing
			return fm, false
		}
	case err != nil && err != io.EOF: // EOF: empty front matter
		fail("", "%v", err)
		return fm, false
	}
	// Decode stops at the end of the first YAML document. A closing "--- " with
	// a trailing space would otherwise drop part of the question silently.
	if dec.Decode(new(yaml.Node)) != io.EOF {
		fail("", "the front matter holds more than one YAML document; check the line --- that ends it")
		return fm, false
	}
	return fm, true
}
