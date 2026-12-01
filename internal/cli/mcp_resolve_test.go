package cli

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestMCPNames(t *testing.T) {
	s := fakeSession(t, false)
	add := map[string]any{"project": "alpha", "task": "design", "date": "2026-01-07", "hours": 1, "description": "by name"}

	var dry, created, moved booked
	s.mustCall("entries_add", withArg(add, "dry_run", true), &dry)
	if dry.target() != [2]int64{1, 11} {
		t.Errorf("dry run target = %v", dry.target())
	}
	s.mustCall("entries_add", add, &created)
	if created.target() != [2]int64{1, 11} {
		t.Errorf("created target = %v", created.target())
	}
	s.mustCall("entries_update", map[string]any{"id": created.ID, "task": "implement"}, &moved)
	if moved.target() != [2]int64{1, 12} {
		t.Errorf("updated target = %v", moved.target())
	}
	// A number stands for an ID, as in the CLI.
	s.mustCall("entries_update", map[string]any{"id": created.ID, "project": 2, "task": 21}, &moved)
	if moved.target() != [2]int64{2, 21} {
		t.Errorf("updated by number = %v", moved.target())
	}
	for _, args := range []map[string]any{{"project": "beta"}, {"project": 2}, {"project_id": 2}} {
		var tasks []booked
		s.mustCall("tasks", args, &tasks)
		if len(tasks) != 1 || tasks[0].ID != 21 {
			t.Errorf("tasks %v = %+v", args, tasks)
		}
	}
	var entries []booked
	s.mustCall("entries", map[string]any{"date": "2026-01-07", "project": 2, "task": "support"}, &entries)
	if len(entries) != 1 {
		t.Errorf("entries filtered = %+v", entries)
	}
}

func TestMCPNameErrors(t *testing.T) {
	s := fakeSession(t, false)
	add := map[string]any{"hours": 1, "description": "d"}
	tests := []struct {
		tool string
		args map[string]any
		kind string
		msg  string
	}{
		{"entries_add", withArg(add, "project", "demo"), "ambiguous", "Demo Project Beta"},
		{"entries_add", withArg(add, "project", "nope"), "not_found", ""},
		{"entries_add", add, "validation", ""},
		{"entries_add", withArg(withArg(add, "project", "alpha"), "project_id", 1), "validation", ""},
		{"tasks", map[string]any{"project": "alpha", "project_id": 1}, "validation", ""},
	}
	for _, tt := range tests {
		text, isErr := s.call(tt.tool, tt.args)
		if !isErr {
			t.Errorf("%s(%v): no error: %s", tt.tool, tt.args, text)
			continue
		}
		var env failure
		if err := json.Unmarshal([]byte(text), &env); err != nil {
			t.Fatal(err)
		}
		if env.Error.Kind != tt.kind || !strings.Contains(env.Error.Message, tt.msg) {
			t.Errorf("%s(%v) = %s", tt.tool, tt.args, text)
		}
		if strings.Contains(text, "--") {
			t.Errorf("%s: message names a flag, not an argument: %s", tt.tool, text)
		}
		if tt.kind == "ambiguous" && !slices.Equal(env.candidateIDs(), []int64{1, 2}) {
			t.Errorf("candidates = %v", env.candidateIDs())
		}
	}
}

func TestMCPInstructionsMentionNames(t *testing.T) {
	for _, want := range []string{"project and task", "ambiguous", "candidates"} {
		if !strings.Contains(mcpInstructions, want) {
			t.Errorf("instructions lack %q", want)
		}
	}
}
