package config

import (
	"strings"
	"testing"
)

func TestParseAliasTarget(t *testing.T) {
	tests := []struct {
		in            string
		project, task int64
		wantErr       bool
	}{
		{in: "69", project: 69},
		{in: "69/928", project: 69, task: 928},
		{in: " 69 / 928 ", project: 69, task: 928},
		{in: "", wantErr: true},
		{in: "abc", wantErr: true},
		{in: "69/", wantErr: true},
		{in: "69/abc", wantErr: true},
		{in: "0", wantErr: true},
		{in: "69/0", wantErr: true},
		{in: "1/2/3", wantErr: true},
	}
	for _, tt := range tests {
		project, task, err := ParseAliasTarget(tt.in)
		if (err != nil) != tt.wantErr || project != tt.project || task != tt.task {
			t.Errorf("ParseAliasTarget(%q) = %d, %d, %v", tt.in, project, task, err)
		}
	}
}

func TestCheckAliases(t *testing.T) {
	tests := []struct {
		name    string
		aliases Aliases
		wantMsg string
	}{
		{name: "none"},
		{name: "valid", aliases: Aliases{"go4": "69", "infomeeting": "69/928"}},
		{name: "bad target", aliases: Aliases{"x": "abc"}, wantMsg: `"x"`},
		{name: "numeric name", aliases: Aliases{"12": "1"}, wantMsg: "number"},
		{name: "empty name", aliases: Aliases{"": "1"}, wantMsg: "empty"},
		{name: "padded name", aliases: Aliases{" a": "1"}, wantMsg: "space"},
		{name: "differ only in case", aliases: Aliases{"A": "1", "a": "2"}, wantMsg: "case"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckAliases(tt.aliases)
			if tt.wantMsg == "" {
				if err != nil {
					t.Fatalf("unexpected: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("err = %v, want substring %q", err, tt.wantMsg)
			}
		})
	}
}
