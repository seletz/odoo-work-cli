package worktime

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/seletz/odoo-work-cli/internal/config"
)

func TestImport_DescriptionTemplate(t *testing.T) {
	const input = `{"days":[{"day":"2026-04-09","categories":[{"category":"Category A","rounded_seconds":900,"text":"Fix it",
		"projects":[{"project":"project-one","key":"1"},{"project":"project-two","key":"2"},{"project":"project-one","key":"3"}],
		"refs":["#31","#32"]}]}]}`
	tests := []struct {
		name    string
		mapping string // the template of the mapping
		option  string
		want    string
	}{
		{name: "the default is the text", want: "Fix it"},
		{name: "of the mapping", mapping: "{category}: {text}", want: "Category A: Fix it"},
		{name: "projects and refs", mapping: "{projects} ({refs})", want: "project-one, project-two (#31, #32)"},
		{name: "fixed text", mapping: "Development", want: "Development"},
		{name: "the mapping wins over the option", mapping: "Development", option: "[[{refs}]] {text}", want: "Development"},
		{name: "the option without a mapping template", option: "[[{refs}]] {text}", want: "[#31, #32] Fix it"},
		{name: "a section", mapping: "{category}[: {refs}]", want: "Category A: #31, #32"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := Parse(strings.NewReader(input))
			if err != nil {
				t.Fatal(err)
			}
			res, err := r.Import([]config.CategoryMapping{{Category: "Category A", ProjectID: 1, Description: tt.mapping}},
				Options{Template: tt.option})
			if err != nil {
				t.Fatal(err)
			}
			if got := res.Lines[0].Description; got != tt.want {
				t.Errorf("description = %q, want %q", got, tt.want)
			}
			if len(res.Truncated) != 0 {
				t.Errorf("truncated = %+v", res.Truncated)
			}
		})
	}
}

// A glob mapping fills {category} with the category, not the pattern.
func TestImport_TemplateOfAGlob(t *testing.T) {
	res, err := report(t, "scratch-1").Import([]config.CategoryMapping{{Category: "scratch-*", ProjectID: 1, Description: "{category}"}}, Options{})
	if err != nil || res.Lines[0].Description != "scratch-1" {
		t.Errorf("lines = %+v, err %v", res.Lines, err)
	}
}

func TestImport_LongDescriptionsAreCut(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
		// from is the length before the cut, 0 for no cut.
		from int
	}{
		{name: "at the limit", text: strings.Repeat("ä", MaxDescription), want: strings.Repeat("ä", MaxDescription)},
		{name: "over it, counted in characters", text: strings.Repeat("ä", MaxDescription+10),
			want: strings.Repeat("ä", MaxDescription-1) + "…", from: MaxDescription + 10},
		{name: "no space before the ellipsis", text: strings.Repeat("a", MaxDescription-2) + " bcd",
			want: strings.Repeat("a", MaxDescription-2) + "…", from: MaxDescription + 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := Parse(strings.NewReader(`{"days":[{"day":"2026-04-09","categories":[{"category":"A","rounded_seconds":900,"text":"` + tt.text + `"}]}]}`))
			if err != nil {
				t.Fatal(err)
			}
			res, err := r.Import([]config.CategoryMapping{{Category: "A", ProjectID: 1}}, Options{})
			if err != nil {
				t.Fatal(err)
			}
			got := res.Lines[0].Description
			if got != tt.want {
				t.Errorf("description has %d characters: %q", utf8.RuneCountInString(got), got)
			}
			if tt.from == 0 {
				if len(res.Truncated) != 0 {
					t.Errorf("truncated = %+v", res.Truncated)
				}
				return
			}
			want := Truncated{Day: "2026-04-09", Category: "A", Line: 1, Length: tt.from}
			if len(res.Truncated) != 1 || res.Truncated[0] != want {
				t.Errorf("truncated = %+v, want %+v", res.Truncated, want)
			}
		})
	}
}
