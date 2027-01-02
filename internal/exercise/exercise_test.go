package exercise

import (
	"slices"
	"strings"
	"testing"

	"github.com/f1code/easyfunlearning/internal/settings"
)

const day = "2026-12-29"

// No Location, as in the CLI.
var cfg = settings.Settings{Checkins: []string{"10:00", "13:00", "16:00"}, LateAfterMinutes: 60, MissingAfter: "19:00"}

const valid = `---
id: verbs
title: Passé composé, 10 verbs
subject: French
checkin: "13:00"
minutes: 15
parent_notes: |
  Verbs with être: 2, 5 and 8.
---
Rewrite each sentence.

---
1. Je mange une pomme.
`

func TestParseDayValid(t *testing.T) {
	want := Exercise{
		ID: "verbs", Date: day, Title: "Passé composé, 10 verbs", Subject: "French",
		Checkin: "13:00", Minutes: 15, ParentNotes: "Verbs with être: 2, 5 and 8.\n",
		Body: "Rewrite each sentence.\n\n---\n1. Je mange une pomme.\n",
	}
	for name, content := range map[string]string{
		"quoted checkin":   valid,
		"unquoted checkin": strings.Replace(valid, `"13:00"`, "13:00", 1),
		"CRLF":             strings.ReplaceAll(valid, "\n", "\r\n"),
	} {
		t.Run(name, func(t *testing.T) {
			got, problems := ParseDay(day, []File{{"verbs.md", content}}, cfg)
			if len(problems) > 0 || !slices.Equal(got, []Exercise{want}) {
				t.Errorf("got %+v, problems %v", got, problems)
			}
		})
	}
}

func TestParseDayAcceptsCheckinOutsideDefaults(t *testing.T) {
	for _, checkin := range []string{"14:15", "18:00"} {
		got, problems := ParseDay(day, []File{{"verbs.md", strings.Replace(valid, "13:00", checkin, 1)}}, cfg)
		if len(problems) > 0 || len(got) != 1 || got[0].Checkin != checkin {
			t.Errorf("%s: got %+v, problems %v", checkin, got, problems)
		}
	}
}

func TestParseDayRejects(t *testing.T) {
	for _, c := range []struct{ name, old, new, field string }{
		{"unknown field", "minutes:", "mintues: 5\nminutes:", "mintues"},
		{"missing id", "id: verbs\n", "", "id"},
		{"missing title", "title: Passé composé, 10 verbs\n", "", "title"},
		{"blank title", "Passé composé, 10 verbs", `" "`, "title"},
		{"title is a list", "Passé composé, 10 verbs", "[a, b]", "title"},
		{"missing subject", "subject: French\n", "", "subject"},
		{"missing checkin", "checkin: \"13:00\"\n", "", "checkin"},
		{"malformed checkin", "13:00", "9:00", "checkin"},
		{"checkin too late", "13:00", "18:01", "checkin"},
		{"missing minutes", "minutes: 15\n", "", "minutes"},
		{"empty minutes", "minutes: 15", "minutes:", "minutes"},
		{"fractional minutes", "minutes: 15", "minutes: 15.5", "minutes"},
		{"octal minutes", "minutes: 15", "minutes: 015", "minutes"},
		{"quoted minutes", "minutes: 15", `minutes: "15"`, "minutes"},
		{"zero minutes", "minutes: 15", "minutes: 0", "minutes"},
		{"overflowing minutes", "minutes: 15", "minutes: 9999999999999999999", "minutes"},
		{"bad id", "id: verbs", "id: Verbs", "id"},
		{"other file name", "id: verbs", "id: nouns", "id"},
		{"blank body", valid[strings.Index(valid, "Rewrite"):], " \n", "body"},
		{"no front matter", "---\nid", "id", ""},
		{"front matter not closed", valid[strings.Index(valid, "---\nRewrite"):], "", ""},
		{"space after closing line", "---\nRewrite", "--- \nRewrite", ""},
		{"field twice", "id: verbs", "id: verbs\nid: verbs", ""},
		{"not YAML", "id: verbs", "id: [", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			content := strings.Replace(valid, c.old, c.new, 1)
			if content == valid {
				t.Fatal("the case changes nothing")
			}
			got, problems := ParseDay(day, []File{{"verbs.md", content}}, cfg)
			idUsable := c.field != "id" && c.field != ""
			if (len(got) == 1) != idUsable || len(problems) != 1 || problems[0].File != "verbs.md" ||
				problems[0].Field != c.field || problems[0].Message == "" {
				t.Errorf("want one problem on field %q, got %+v, exercises %v", c.field, problems, got)
			}
		})
	}
}

func TestParseDayEmptyFrontMatter(t *testing.T) {
	_, problems := ParseDay(day, []File{{"verbs.md", "---\n---\nRewrite.\n"}}, cfg)
	var fields []string
	for _, p := range problems {
		fields = append(fields, p.Field)
	}
	if !slices.Equal(fields, []string{"id", "title", "subject", "checkin", "minutes"}) {
		t.Errorf("problems: %+v", problems)
	}
}

func TestParseDayBadDate(t *testing.T) {
	for _, date := range []string{"", "2026-02-30", "2026-2-3", "29/12/2026"} {
		got, problems := ParseDay(date, []File{{"verbs.md", valid}}, cfg)
		if len(got) != 0 || len(problems) != 1 || problems[0].File != "" || problems[0].Field != "date" {
			t.Errorf("%q: got %v, problems %+v", date, got, problems)
		}
	}
}

func TestParseDayReportsEveryProblem(t *testing.T) {
	named := func(id string) string { return strings.Replace(valid, "id: verbs", "id: "+id, 1) }
	bad := strings.NewReplacer("id: verbs", "id: bad", "13:00", "25:00", "minutes: 15", "minutes: 0").Replace(valid)
	got, problems := ParseDay(day, []File{
		{"verbs.md", valid},
		{"bad.md", bad},
		{"verbs.md", valid},
		{"other.md", named("misnamed")},
		{"nouns.md", named("nouns")},
	}, cfg)

	var ids, where []string
	for _, e := range got {
		ids = append(ids, e.ID)
	}
	for _, p := range problems {
		where = append(where, p.File+" "+p.Field)
	}
	if !slices.Equal(ids, []string{"verbs", "bad", "nouns"}) {
		t.Errorf("exercises: %v", ids)
	}
	if len(got) > 1 && (got[1].Date != day || got[1].Checkin != "") {
		t.Errorf("exercise with a problem: %+v", got[1])
	}
	if !slices.Equal(where, []string{"bad.md checkin", "bad.md minutes", "verbs.md id", "other.md id"}) {
		t.Errorf("problems: %+v", problems)
	}
}
