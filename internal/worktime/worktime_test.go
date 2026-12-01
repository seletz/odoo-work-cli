package worktime

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/booking"
	"github.com/seletz/odoo-work-cli/internal/config"
)

func sample(t *testing.T) *Report {
	t.Helper()
	f, err := os.Open("testdata/worktime.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	r, err := Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

var mapping = []config.CategoryMapping{
	{Category: "Category A", ProjectID: 1, TaskID: 13},
	{Category: "Category B", ProjectID: 2},
}

// importLines is the lines of an import without options but the date.
func importLines(r *Report, mapping []config.CategoryMapping, date string) ([]booking.Line, error) {
	res, err := r.Import(mapping, Options{Date: date})
	return res.Lines, err
}

func TestLines(t *testing.T) {
	a9 := booking.Line{N: 1, Date: "2026-04-09", ProjectID: 1, TaskID: 13, Hours: "1:45", Description: "project-one: Fix the importer (#31)"}
	b9 := booking.Line{N: 2, Date: "2026-04-09", ProjectID: 2, Hours: "1:30", Description: "project-two: Review & <docs>"}
	a10 := booking.Line{N: 3, Date: "2026-04-10", ProjectID: 1, TaskID: 13, Hours: "0:45", Description: "project-one: Release preparation"}
	only10 := a10
	only10.N = 1
	tests := []struct {
		name string
		date string
		want []booking.Line
	}{
		{"every day; 0 hours skipped, no mapping needed for them", "", []booking.Line{a9, b9, a10}},
		{"one day", "2026-04-10", []booking.Line{only10}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := importLines(sample(t), mapping, tt.date)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("lines = %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// A mapping by reference passes the reference on: the batch resolves it.
func TestLines_References(t *testing.T) {
	byRef := []config.CategoryMapping{
		{Category: "Category A", Project: "Portal", Task: "Code review"},
		{Category: "Category B", ProjectID: 2, Task: "Support"},
	}
	got, err := importLines(sample(t), byRef, "2026-04-09")
	if err != nil {
		t.Fatal(err)
	}
	want := []booking.Line{
		{N: 1, Date: "2026-04-09", Project: "Portal", Task: "Code review", Hours: "1:45", Description: "project-one: Fix the importer (#31)"},
		{N: 2, Date: "2026-04-09", ProjectID: 2, Task: "Support", Hours: "1:30", Description: "project-two: Review & <docs>"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("lines = %+v\nwant %+v", got, want)
	}
}

func TestLines_Errors(t *testing.T) {
	tests := []struct {
		name    string
		mapping []config.CategoryMapping
		date    string
		want    []string
	}{
		{"every unmapped category, once", nil, "", []string{`unmapped categories "Category A", "Category B"; nothing was written`, "[[mapping]]"}},
		{"one unmapped, exact match only", []config.CategoryMapping{{Category: "category a", ProjectID: 1}, mapping[1]}, "", []string{`unmapped category "Category A";`}},
		{"invalid date", mapping, "9.4.", []string{`invalid date "9.4.": expected YYYY-MM-DD`}},
		{"day not covered", mapping, "2026-05-01", []string{"no day 2026-05-01", "2026-04-09", "2026-04-11"}},
		{"nothing to book", mapping, "2026-04-11", []string{"nothing to book"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := importLines(sample(t), tt.mapping, tt.date)
			if apperr.KindOf(err) != apperr.KindValidation {
				t.Fatalf("err = %v, kind %q", err, apperr.KindOf(err))
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q lacks %q", err, want)
				}
			}
		})
	}
}

// total-recall lists projects without a category rule as "uncategorized";
// their time is in the day cells, under the project name as category.
func TestLines_Uncategorized(t *testing.T) {
	cellB := Uncategorized{Day: "2026-04-09", Project: "Category B", Category: "Category B", Seconds: 5400, Text: "project-two: Review & <docs>", Line: 2}
	const other = `{"project":"loose","key":"loose","raw_seconds":600}`
	tests := []struct {
		name  string
		input string // empty: the sample
		date  string
		want  []Uncategorized
	}{
		{name: "booked with its line", want: []Uncategorized{cellB}},
		{name: "day without such time", date: "2026-04-10"},
		{
			name: "rounded to nothing, so not booked",
			input: `{"days":[{"day":"2026-04-09","categories":[
				{"category":"Category B","rounded_seconds":900,"text":"b"},
				{"category":"loose","rounded_seconds":0,"text":"loose: x","projects":[{"project":"loose","key":"loose","raw_seconds":200,"rounded_seconds":0}]}]}],
				"uncategorized":[` + other + `]}`,
			want: []Uncategorized{{Day: "2026-04-09", Project: "loose", Category: "loose", Seconds: 200, Text: "loose: x"}},
		},
		{
			name:  "in no day cell: reported, never dropped silently",
			input: `{"days":[{"day":"2026-04-09","categories":[{"category":"Category B","rounded_seconds":900,"text":"b"}]}],"uncategorized":[` + other + `]}`,
			date:  "2026-04-09",
			want:  []Uncategorized{{Project: "loose", Seconds: 600}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := sample(t)
			if tt.input != "" {
				var err error
				if r, err = Parse(strings.NewReader(tt.input)); err != nil {
					t.Fatal(err)
				}
			}
			res, err := r.Import(mapping, Options{Date: tt.date})
			if err != nil {
				t.Fatal(err)
			}
			got := res.Uncategorized
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("uncategorized = %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// Seconds off the minute grid must not be rounded: hours stay as given.
func TestLines_HoursAsGiven(t *testing.T) {
	r, err := Parse(strings.NewReader(`{"days":[{"day":"2026-04-09","categories":[{"category":"Category B","rounded_seconds":90,"text":"x"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := importLines(r, mapping, "")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Hours != "0.025" {
		t.Errorf("hours = %q, want 0.025", got[0].Hours)
	}
}

func TestParse_Errors(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"empty", "", "not valid JSON"},
		{"table output", "DAY  CATEGORY\n", "not valid JSON"},
		{"other JSON", `{"total":{}}`, "no days"},
		{"workday output", `{"days":[{"day":"2026-04-09","first":"x"}]}`, "no categories"},
		{"no day", `{"days":[{"categories":[]}]}`, "day 1: invalid date"},
		{"no rounded value", `{"days":[{"day":"2026-04-09","categories":[{"category":"A","text":"x"}]}]}`, "rounded_seconds"},
		{"no category name", `{"days":[{"day":"2026-04-09","categories":[{"rounded_seconds":900}]}]}`, "category is missing"},
		{"negative time", `{"days":[{"day":"2026-04-09","categories":[{"category":"A","rounded_seconds":-1}]}]}`, "rounded_seconds"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tt.input))
			if apperr.KindOf(err) != apperr.KindValidation || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want validation containing %q", err, tt.want)
			}
		})
	}
}
