package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/output/outputtest"
)

// batchFile writes the lines to a temporary file and returns its path.
func batchFile(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "day.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const (
	lineDup    = `{"date":"2026-07-14","project_id":3,"task_id":5,"hours":"1:30","description":"code review"}`
	lineNoTask = `{"date":"2026-07-14","project_id":3,"hours":0.5,"description":"standup"}`
)

type errorEnvelope struct {
	Error struct {
		Kind    string          `json:"kind"`
		Message string          `json:"message"`
		Details []apperr.Detail `json:"details"`
	} `json:"error"`
}

func decodeError(t *testing.T, out []byte) errorEnvelope {
	t.Helper()
	outputtest.AssertObject(t, output.SchemaError, out)
	var e errorEnvelope
	if err := json.Unmarshal(out, &e); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return e
}

func detailLines(ds []apperr.Detail) []int {
	var n []int
	for _, d := range ds {
		n = append(n, d.Line)
	}
	return n
}

func TestEntriesAddBatch_DryRun(t *testing.T) {
	fake := populated()
	file := batchFile(t, lineDup, "", lineNoTask)
	code, out, stderr := execute(t, fakeSetup(fake), "entries", "add", "--file", file, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	assertNoWrites(t, fake)
	if n := outputtest.AssertList(t, output.SchemaEntryDryRun, out); n != 2 {
		t.Fatalf("got %d proposals, want 2", n)
	}
	var got []output.EntryDryRun
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if *got[0].Task != "Review" || *got[0].Project != "Internal" || got[0].Hours != 1.5 {
		t.Errorf("line 1 not resolved: %+v", got[0])
	}
	if len(got[0].Duplicates) != 1 || got[0].Duplicates[0].ID != 11 {
		t.Errorf("line 1 duplicates = %+v, want entry 11", got[0].Duplicates)
	}
	if len(got[1].Duplicates) != 0 || got[1].Description != "standup" {
		t.Errorf("line 3 = %+v", got[1])
	}
}

func TestEntriesAddBatch_DryRunTable(t *testing.T) {
	code, out, stderr := execute(t, fakeSetup(populated()), "entries", "add", "--file", batchFile(t, lineDup, lineNoTask), "--dry-run")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	for _, want := range []string{
		"Dry run: would create 2 entries (2:00); nothing was written.",
		"Line 1: 2026-07-14  1:30  Internal (3) / Review (5)  code review",
		"  Warning: possible duplicate of entry 11 (same day, project, task and description)",
		"Line 2: 2026-07-14  0:30  Internal (3)  standup",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestEntriesAddBatch_ValidatesEveryLineFirst(t *testing.T) {
	tests := []struct {
		name      string
		lines     []string
		wantLines []int
		wantMsg   string
	}{
		{
			name:      "static errors, no connection needed",
			lines:     []string{lineNoTask, `{"date":"2026-07-14","project_id":3,"hours":0,"description":"x"}`, `{"date":"14.7.","project_id":3,"hours":1,"description":"x"}`},
			wantLines: []int{2, 3},
			wantMsg:   "2 of 3 lines are invalid; nothing was written:\n  line 2: hours must be greater than zero\n  line 3: invalid date",
		},
		{
			name:      "unknown project and foreign task",
			lines:     []string{`{"date":"2026-07-14","project_id":77,"hours":1,"description":"x"}`, lineNoTask, `{"date":"2026-07-14","project_id":4,"task_id":5,"hours":1,"description":"x"}`},
			wantLines: []int{1, 3},
			wantMsg:   "  line 1: project 77 does not exist\n  line 3: task 5 belongs to project 3, not to project 4",
		},
		{
			name:      "not JSON",
			lines:     []string{lineNoTask, "date=2026-07-14"},
			wantLines: []int{2},
			wantMsg:   "1 of 2 lines is invalid",
		},
	}
	for _, tt := range tests {
		for _, dry := range []bool{true, false} {
			name := tt.name + map[bool]string{true: " dry run", false: " write"}[dry]
			t.Run(name, func(t *testing.T) {
				fake := populated()
				args := []string{"entries", "add", "--file", batchFile(t, tt.lines...), "--json"}
				if dry {
					args = append(args, "--dry-run")
				}
				code, out, _ := execute(t, fakeSetup(fake), args...)
				if code != 1 {
					t.Fatalf("exit %d, want 1: %s", code, out)
				}
				assertNoWrites(t, fake)
				e := decodeError(t, out)
				if e.Error.Kind != "validation" {
					t.Errorf("kind = %q", e.Error.Kind)
				}
				if !strings.Contains(e.Error.Message, tt.wantMsg) {
					t.Errorf("message = %q, want it to contain %q", e.Error.Message, tt.wantMsg)
				}
				if got := detailLines(e.Error.Details); !reflect.DeepEqual(got, tt.wantLines) {
					t.Errorf("detail lines = %v, want %v", got, tt.wantLines)
				}
			})
		}
	}
}

func TestEntriesAddBatch_Writes(t *testing.T) {
	fake := populated()
	code, out, stderr := execute(t, fakeSetup(fake), "entries", "add", "--file", batchFile(t, lineDup, lineNoTask), "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	if n := outputtest.AssertList(t, output.SchemaEntry, out); n != 2 {
		t.Fatalf("got %d entries, want 2", n)
	}
	var got []output.Entry
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got[0].ID != 99 || got[1].ID != 100 || got[1].Description != "standup" {
		t.Errorf("created = %+v", got)
	}
	want := []odoo.TimesheetWriteParams{
		{ProjectID: 3, TaskID: 5, Date: "2026-07-14", Name: "code review", Hours: 1.5},
		{ProjectID: 3, Date: "2026-07-14", Name: "standup", Hours: 0.5},
	}
	if !reflect.DeepEqual(fake.Created, want) {
		t.Errorf("created %+v, want %+v", fake.Created, want)
	}
}

func TestEntriesAddBatch_WriteTable(t *testing.T) {
	code, out, stderr := execute(t, fakeSetup(populated()), "entries", "add", "--file", batchFile(t, lineDup, lineNoTask))
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	want := "Created entry 99 (line 1)\nCreated entry 100 (line 2)\nCreated 2 entries (2:00)\n"
	if string(out) != want {
		t.Errorf("output =\n%s\nwant\n%s", out, want)
	}
}

func TestEntriesAddBatch_FailureMidway(t *testing.T) {
	third := `{"date":"2026-07-15","project_id":3,"hours":1,"description":"third"}`
	tests := []struct {
		name        string
		extra       []string
		wantDeleted []int64
		wantMsg     string
		wantDetails []apperr.Detail
	}{
		{
			name:    "keeps what was created",
			wantMsg: "line 2: odoo said no; entry 99 (line 1) was created and is kept; lines 2 to 3 were not written",
			wantDetails: []apperr.Detail{
				{Line: 1, Message: "created", EntryID: 99},
				{Line: 2, Kind: apperr.KindConflict, Message: "odoo said no"},
			},
		},
		{
			name:        "all or nothing deletes it again",
			extra:       []string{"--all-or-nothing"},
			wantDeleted: []int64{99},
			wantMsg:     "line 2: odoo said no; entry 99 (line 1) was deleted again (--all-or-nothing); nothing was written",
			wantDetails: []apperr.Detail{
				{Line: 1, Message: "created and deleted again", EntryID: 99},
				{Line: 2, Kind: apperr.KindConflict, Message: "odoo said no"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := populated()
			fake.CreateFailAt, fake.CreateErr = 2, apperr.New(apperr.KindConflict, "odoo said no")
			args := append([]string{"entries", "add", "--file", batchFile(t, lineDup, lineNoTask, third), "--json"}, tt.extra...)
			code, out, _ := execute(t, fakeSetup(fake), args...)
			if code != 1 {
				t.Fatalf("exit %d, want 1: %s", code, out)
			}
			e := decodeError(t, out)
			if e.Error.Kind != "conflict" {
				t.Errorf("kind = %q, want the kind of the failed write", e.Error.Kind)
			}
			if e.Error.Message != tt.wantMsg {
				t.Errorf("message =\n%q\nwant\n%q", e.Error.Message, tt.wantMsg)
			}
			if !reflect.DeepEqual(e.Error.Details, tt.wantDetails) {
				t.Errorf("details = %+v, want %+v", e.Error.Details, tt.wantDetails)
			}
			if !reflect.DeepEqual(fake.Deleted, tt.wantDeleted) {
				t.Errorf("deleted %v, want %v", fake.Deleted, tt.wantDeleted)
			}
			if len(fake.Created) != 1 {
				t.Errorf("created %d entries after the failure, want 1", len(fake.Created))
			}
		})
	}
}

func TestEntriesAddBatch_InlineEntries(t *testing.T) {
	fake := populated()
	code, out, stderr := execute(t, fakeSetup(fake), "entries", "add", "--entries", "["+lineDup+","+lineNoTask+"]", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	if n := outputtest.AssertList(t, output.SchemaEntryDryRun, out); n != 2 {
		t.Errorf("got %d proposals, want 2", n)
	}
}

func TestEntriesAddBatch_FlagConflicts(t *testing.T) {
	file := batchFile(t, lineNoTask)
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"file and single-entry flags", []string{"--file", file, "--project-id", "3"}, "--file and --entries replace --project-id"},
		{"file and entries", []string{"--file", file, "--entries", "[]"}, "--file and --entries"},
		{"all-or-nothing without a batch", []string{"--project-id", "3", "--hours", "1", "--description", "x", "--all-or-nothing"}, "--all-or-nothing needs --file or --entries"},
		{"single entry lacks flags", []string{"--project-id", "3"}, `required flag(s) "description", "hours" not set`},
		{"missing file", []string{"--file", filepath.Join(t.TempDir(), "nope.jsonl")}, "nope.jsonl"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := populated()
			code, out, _ := execute(t, fakeSetup(fake), append([]string{"entries", "add", "--json"}, tt.args...)...)
			if code != 1 {
				t.Fatalf("exit %d, want 1: %s", code, out)
			}
			assertNoWrites(t, fake)
			e := decodeError(t, out)
			if e.Error.Kind != "validation" || !strings.Contains(e.Error.Message, tt.want) {
				t.Errorf("error = %+v, want validation containing %q", e.Error, tt.want)
			}
		})
	}
}

func TestEntriesAddBatch_NetworkErrorDuringResolveAborts(t *testing.T) {
	fake := populated()
	fake.Err = errors.New("dial tcp: connection refused")
	code, out, _ := execute(t, fakeSetup(fake), "entries", "add", "--file", batchFile(t, lineNoTask), "--json")
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if e := decodeError(t, out); len(e.Error.Details) != 0 {
		t.Errorf("details for a non-line error: %+v", e.Error.Details)
	}
}
