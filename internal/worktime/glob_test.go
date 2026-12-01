package worktime

import (
	"reflect"
	"strings"
	"testing"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/config"
)

// report is a day with one quarter hour per category.
func report(t *testing.T, categories ...string) *Report {
	t.Helper()
	cells := make([]string, len(categories))
	for i, c := range categories {
		cells[i] = `{"category":"` + c + `","rounded_seconds":900,"text":"work"}`
	}
	r, err := Parse(strings.NewReader(`{"days":[{"day":"2026-04-09","categories":[` + strings.Join(cells, ",") + `]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestImport_GlobCategories(t *testing.T) {
	const scratch = "~/Library/App/scratch-2026-04-09"
	tests := []struct {
		name     string
		category string
		mapping  []config.CategoryMapping
		// project is the project of the line, 0 for an error.
		project int64
		errs    []string
	}{
		{name: "star crosses slashes", category: scratch,
			mapping: []config.CategoryMapping{{Category: "~/Library/*", ProjectID: 1}}, project: 1},
		{name: "star in the middle", category: scratch,
			mapping: []config.CategoryMapping{{Category: "~/Library/*/scratch-*", ProjectID: 1}}, project: 1},
		{name: "star matches nothing too", category: "scratch-",
			mapping: []config.CategoryMapping{{Category: "scratch-*", ProjectID: 1}}, project: 1},
		{name: "question mark is one character", category: "run-ä",
			mapping: []config.CategoryMapping{{Category: "run-?", ProjectID: 1}}, project: 1},
		{name: "question mark is not two", category: "run-10",
			mapping: []config.CategoryMapping{{Category: "run-?", ProjectID: 1}}, errs: []string{`unmapped category "run-10"`}},
		{name: "the whole name must match", category: "my-scratch-1",
			mapping: []config.CategoryMapping{{Category: "scratch-*", ProjectID: 1}}, errs: []string{"unmapped"}},
		{name: "other characters are literal", category: "a.b[1]",
			mapping: []config.CategoryMapping{{Category: "a.b[1]*", ProjectID: 1}}, project: 1},
		{name: "a dot is no wildcard", category: "aXb",
			mapping: []config.CategoryMapping{{Category: "a.b*", ProjectID: 1}}, errs: []string{"unmapped"}},
		{name: "an exact match wins over globs", category: "scratch-1",
			mapping: []config.CategoryMapping{{Category: "scratch-*", ProjectID: 2}, {Category: "scratch-1", ProjectID: 1}, {Category: "*-1", ProjectID: 3}}, project: 1},
		{name: "several globs are an error naming them", category: "scratch-1",
			mapping: []config.CategoryMapping{{Category: "scratch-*", ProjectID: 2}, {Category: "other-*", ProjectID: 4}, {Category: "*-1", ProjectID: 3}},
			errs:    []string{`category "scratch-1" matches several [[mapping]] patterns: "scratch-*", "*-1"`, "nothing was written"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := importLines(report(t, tt.category), tt.mapping, "")
			if tt.project != 0 {
				if err != nil || len(got) != 1 || got[0].ProjectID != tt.project {
					t.Fatalf("lines = %+v, err %v; want project %d", got, err, tt.project)
				}
				return
			}
			if apperr.KindOf(err) != apperr.KindValidation {
				t.Fatalf("err = %v", err)
			}
			for _, want := range tt.errs {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q lacks %q", err, want)
				}
			}
		})
	}
}

// One round names every unmapped and every ambiguous category.
func TestImport_AllMappingProblemsAtOnce(t *testing.T) {
	mapping := []config.CategoryMapping{{Category: "a*", ProjectID: 1}, {Category: "*1", ProjectID: 2}}
	_, err := importLines(report(t, "a1", "zzz"), mapping, "")
	for _, want := range []string{`"a1" matches several`, `unmapped category "zzz"`} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v lacks %q", err, want)
		}
	}
}

func TestImport_Skip(t *testing.T) {
	skipB := []config.CategoryMapping{{Category: "Category A", ProjectID: 1}, {Category: "Category B", Skip: true}}
	res, err := sample(t).Import(skipB, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Lines) != 2 || res.Lines[0].N != 1 || res.Lines[1].N != 2 || res.Lines[1].Date != "2026-04-10" {
		t.Errorf("lines = %+v", res.Lines)
	}
	want := []Skipped{{Day: "2026-04-09", Category: "Category B", Seconds: 5400}}
	if !reflect.DeepEqual(res.Skipped, want) {
		t.Errorf("skipped = %+v, want %+v", res.Skipped, want)
	}
	// Its uncategorized time is not booked by any line.
	if len(res.Uncategorized) != 1 || res.Uncategorized[0].Line != 0 || res.Uncategorized[0].Day != "2026-04-09" {
		t.Errorf("uncategorized = %+v", res.Uncategorized)
	}
}

func TestImport_SkipByGlobAndWithoutTime(t *testing.T) {
	// "Category Zero" has no time, so there is nothing to report as skipped.
	res, err := sample(t).Import([]config.CategoryMapping{
		{Category: "Category A", ProjectID: 1}, {Category: "Category *", Skip: true},
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].Category != "Category B" {
		t.Errorf("skipped = %+v", res.Skipped)
	}
}

// With every category skipped there is nothing to book, and the error says
// what was skipped.
func TestImport_EverythingSkipped(t *testing.T) {
	_, err := importLines(report(t, "scratch-1"), []config.CategoryMapping{{Category: "scratch-*", Skip: true}}, "")
	for _, want := range []string{"nothing to book", "skipped", "2026-04-09 \"scratch-1\" (0:15)"} {
		if apperr.KindOf(err) != apperr.KindValidation || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v lacks %q", err, want)
		}
	}
}
