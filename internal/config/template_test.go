package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckDescriptionTemplate(t *testing.T) {
	tests := []struct {
		name     string
		template string
		want     string // empty: valid
	}{
		{"every field", "{category}: {text} ({projects}; {refs})", ""},
		{"fixed text", "Development", ""},
		{"a field twice", "{text} {text}", ""},
		{"unknown field", "{txt}", `unknown placeholder "{txt}": use {text}, {category}, {projects}, {refs}`},
		{"every unknown field", "{a} {text} {B}", `unknown placeholders "{a}", "{B}"`},
		{"case matters", "{Text}", `"{Text}"`},
		{"empty braces", "x {}", `"{}"`},
		{"not closed", "{text", "unmatched {"},
		{"not opened", "text}", "unmatched }"},
		{"nested braces", "{{text}}", "unmatched"},
		{"blank", "  ", "must not be blank"},
		{"sections", "{category}[: {refs}] {projects}[ ({refs})]", ""},
		{"a section with two placeholders", "[{category}/{refs} ]{text}", ""},
		{"literal brackets", "[[x]] [[{text}]]", ""},
		{"literal brackets inside a section", "[ [[{refs}]]]", ""},
		{"section without a placeholder", "{text}[ draft]", `the section "[ draft]" has no placeholder: write [[ and ]] for literal brackets`},
		{"empty section", "{text}[]", `the section "[]" has no placeholder`},
		{"section with literals only", "[ [[x]] ]", "has no placeholder"},
		{"section not closed", "{text}[: {refs}", "unmatched [: write [[ for a literal ["},
		{"section not opened", "{refs}] x", "unmatched ]: write ]] for a literal ]"},
		{"a pair is a literal, so the section stays open", "[{refs}]]", "unmatched ["},
		{"nested", "[a [{refs}] b]", "sections cannot be nested"},
		{"unknown field in a section", "[{title}]", `unknown placeholder "{title}"`},
		{"placeholder cut by a section", "{te[xt}]{refs}", "unmatched"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckDescriptionTemplate(tt.template)
			if tt.want == "" {
				if err != nil {
					t.Errorf("err = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestExpandDescription(t *testing.T) {
	f := DescriptionFields{Text: "did {refs}", Category: "A", Projects: "one, two", Refs: "#1, #2"}
	tests := []struct{ template, want string }{
		{"{text}", "did {refs}"}, // values are not expanded again
		{"{category}: {text}", "A: did {refs}"},
		{"{projects} [[{refs}]]", "one, two [#1, #2]"},
		{"fixed", "fixed"},
	}
	for _, tt := range tests {
		if got := ExpandDescription(tt.template, f); got != tt.want {
			t.Errorf("%q = %q, want %q", tt.template, got, tt.want)
		}
	}
}

func TestExpandDescription_Sections(t *testing.T) {
	full := DescriptionFields{Text: "work [x]", Category: "A", Projects: "one", Refs: "#1"}
	noRefs := DescriptionFields{Text: "work", Category: "A", Projects: "one"}
	tests := []struct {
		name     string
		template string
		fields   DescriptionFields
		want     string
	}{
		{"kept", "{category}[: {refs}]", full, "A: #1"},
		{"dropped", "{category}[: {refs}]", noRefs, "A"},
		{"the example with parentheses", "{projects}[ ({refs})]", full, "one (#1)"},
		{"the same without refs", "{projects}[ ({refs})]", noRefs, "one"},
		{"one empty placeholder drops the whole section", "x[ {category} {refs}]", noRefs, "x"},
		{"each section on its own", "[{refs} ][{category} ]{text}", noRefs, "A work"},
		{"a blank value is empty", "x[ ({refs})]", DescriptionFields{Refs: "  "}, "x"},
		{"outside a section an empty value stays empty", "({refs})", noRefs, "()"},
		{"literal brackets", "[[{category}]] {text}", noRefs, "[A] work"},
		{"literal brackets inside a section", "x[ [[{refs}]]]", full, "x [#1]"},
		{"literal brackets inside a dropped section", "x[ [[{refs}]]]", noRefs, "x"},
		{"brackets in values are text", "[{text}]", full, "work [x]"},
		{"the result is trimmed", " \t{category}[: {refs}] \n", noRefs, "A"},
		{"trimmed after a section is dropped", "[{refs}] {text} [{refs}]", noRefs, "work"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := CheckDescriptionTemplate(tt.template); err != nil {
				t.Fatal(err)
			}
			if got := ExpandDescription(tt.template, tt.fields); got != tt.want {
				t.Errorf("%q = %q, want %q", tt.template, got, tt.want)
			}
		})
	}
}

func TestLoadFromTOML_MappingDescription(t *testing.T) {
	p := writeMappingConfig(t, filepath.Join(t.TempDir(), "c.toml"), "[[mapping]]\ncategory=\"A\"\nproject_id=1\ndescription=\"{category}: {text}\"\n")
	cfg, err := LoadFromTOML(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Mapping[0].Description != "{category}: {text}" {
		t.Errorf("mapping = %+v", cfg.Mapping)
	}
}
