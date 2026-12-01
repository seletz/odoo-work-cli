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
		{"nested", "{{text}}", "unmatched"},
		{"blank", "  ", "must not be blank"},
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
		{"{projects} [{refs}]", "one, two [#1, #2]"},
		{"fixed", "fixed"},
	}
	for _, tt := range tests {
		if got := ExpandDescription(tt.template, f); got != tt.want {
			t.Errorf("%q = %q, want %q", tt.template, got, tt.want)
		}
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
