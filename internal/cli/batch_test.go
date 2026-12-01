package cli

import (
	"encoding/json"
	"errors"
	"fmt"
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

type batchDryRun struct {
	DryRun  bool `json:"dry_run"`
	Entries []struct {
		Line        int               `json:"line"`
		Project     *string           `json:"project"`
		Task        *string           `json:"task"`
		Hours       float64           `json:"hours"`
		Description string            `json:"description"`
		Duplicates  []json.RawMessage `json:"duplicates"`
	} `json:"entries"`
	Days []struct {
		Date            string  `json:"date"`
		Hours           float64 `json:"hours"`
		Minutes         int     `json:"minutes"`
		BookedHours     float64 `json:"booked_hours"`
		BookedMinutes   int     `json:"booked_minutes"`
		AttendedHours   float64 `json:"attended_hours"`
		AttendedMinutes int     `json:"attended_minutes"`
		UnbookedHours   float64 `json:"unbooked_hours"`
		UnbookedMinutes int     `json:"unbooked_minutes"`
	} `json:"days"`
}

func decodeBatchDryRun(t *testing.T, out []byte) batchDryRun {
	t.Helper()
	outputtest.AssertObject(t, output.SchemaEntryBatchDryRun, out)
	var got batchDryRun
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestEntriesAddBatch_DryRun(t *testing.T) {
	fake := populated()
	file := batchFile(t, lineDup, "", lineNoTask)
	code, out, stderr := execute(t, fakeSetup(fake), "entries", "add", "--file", file, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	assertNoWrites(t, fake)
	got := decodeBatchDryRun(t, out)
	if !got.DryRun || len(got.Entries) != 2 {
		t.Fatalf("got %s", out)
	}
	e1, e3 := got.Entries[0], got.Entries[1]
	if e1.Line != 1 || *e1.Task != "Review" || *e1.Project != "Internal" || e1.Hours != 1.5 {
		t.Errorf("line 1 not resolved: %+v", e1)
	}
	if len(e1.Duplicates) != 1 || !strings.Contains(string(e1.Duplicates[0]), `"id": 11`) {
		t.Errorf("line 1 duplicates = %s, want entry 11", e1.Duplicates)
	}
	if e3.Line != 3 || len(e3.Duplicates) != 0 || e3.Description != "standup" {
		t.Errorf("line 3 = %+v", e3)
	}
	// 2026-07-14: 2:00 in the batch, entry 11 (1:30) booked, 4:00 attended.
	if len(got.Days) != 1 {
		t.Fatalf("days = %+v", got.Days)
	}
	d := got.Days[0]
	if d.Date != "2026-07-14" || d.Hours != 2 || d.Minutes != 120 || d.BookedHours != 1.5 || d.BookedMinutes != 90 ||
		d.AttendedHours != 4 || d.AttendedMinutes != 240 || d.UnbookedHours != 0.5 || d.UnbookedMinutes != 30 {
		t.Errorf("day = %+v", d)
	}
}

func TestEntriesAddBatch_DuplicatesWithinTheFile(t *testing.T) {
	twin := `{"date":"2026-07-15","project_id":3,"hours":1,"description":"twin"}`
	// A task-only line resolves to project 3, so it duplicates nothing here.
	code, out, stderr := execute(t, fakeSetup(populated()), "entries", "add", "--entries",
		twin+"\n"+lineNoTask+"\n"+` {"date":"2026-07-15","project_id":3,"hours":2,"description":" twin "}`, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	got := decodeBatchDryRun(t, out)
	want := map[int]string{1: `[{"line":3}]`, 2: `[]`, 3: `[{"line":1}]`}
	for _, e := range got.Entries {
		raw, _ := json.Marshal(e.Duplicates)
		if e.Duplicates == nil {
			raw = []byte("[]")
		}
		if string(raw) != want[e.Line] {
			t.Errorf("line %d duplicates = %s, want %s", e.Line, raw, want[e.Line])
		}
	}

	code, out, _ = execute(t, fakeSetup(populated()), "entries", "add", "--entries", twin+"\n"+twin, "--dry-run")
	if code != 0 || !strings.Contains(string(out), "  Warning: possible duplicate of line 2 (same day, project, task and description)") {
		t.Errorf("table output lacks the line duplicate:\n%s", out)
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
		"Per day (this batch, already booked, attended, unbooked after it):",
		"  2026-07-14  2:00  1:30  4:00  0:30",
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
			name: "every kind of error in one round",
			lines: []string{
				lineNoTask,
				"date=2026-07-14",
				`{"date":"2026-07-14","project_id":3,"hours":0,"description":"x"}`,
				`{"date":"2026-07-14","project_id":77,"hours":1,"description":"x"}`,
				`{"date":"2026-07-14","project_id":4,"task_id":5,"hours":1,"description":"x"}`,
			},
			wantLines: []int{2, 3, 4, 5},
			wantMsg:   "4 of 5 lines are invalid; nothing was written:\n  line 2: not a valid entry",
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
	want := "Warning: 2026-07-14: already booked 1:30, this adds 2:00\nCreated entry 99 (line 1)\nCreated entry 100 (line 2)\nCreated 2 entries (2:00)\n"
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
	if got := decodeBatchDryRun(t, out); len(got.Entries) != 2 {
		t.Errorf("got %d proposals, want 2", len(got.Entries))
	}
}

func TestEntriesAddBatch_LocalErrorsSurviveAFailedConnection(t *testing.T) {
	fake := populated()
	fake.Err = errors.New("dial tcp: connection refused")
	bad := `{"date":"2026-07-14","project_id":3,"hours":0,"description":"x"}`
	code, out, _ := execute(t, fakeSetup(fake), "entries", "add", "--file", batchFile(t, lineNoTask, bad), "--json")
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	e := decodeError(t, out)
	if e.Error.Kind != "validation" || !reflect.DeepEqual(detailLines(e.Error.Details), []int{2}) {
		t.Errorf("error = %+v", e.Error)
	}
	if !strings.Contains(e.Error.Message, "projects and tasks of the other lines were not checked: dial tcp: connection refused") {
		t.Errorf("message = %q", e.Error.Message)
	}
}

// TestEntriesAddBatch_FakeBackendFailCreate: ODOO_WORK_CLI_FAKE_FAIL_CREATE
// makes the n-th create of the fake backend fail, so --all-or-nothing can
// be tried end to end.
func TestEntriesAddBatch_FakeBackendFailCreate(t *testing.T) {
	useFakeBackend(t)
	t.Setenv("ODOO_WORK_CLI_FAKE_FAIL_CREATE", "3")
	const date = "2026-01-20"
	var lines []string
	for i := 1; i <= 3; i++ {
		lines = append(lines, fmt.Sprintf(`{"date":%q,"project_id":1,"hours":1,"description":"line %d"}`, date, i))
	}
	file := batchFile(t, lines...)
	for _, tt := range []struct {
		extra    []string
		wantLeft int
	}{{nil, 2}, {[]string{"--all-or-nothing"}, 0}} {
		code, out, _ := execute(t, noSetup(t), append([]string{"entries", "add", "--file", file, "--json"}, tt.extra...)...)
		if code != 1 {
			t.Fatalf("%v: exit %d: %s", tt.extra, code, out)
		}
		e := decodeError(t, out)
		if !reflect.DeepEqual(detailLines(e.Error.Details), []int{1, 2, 3}) || !strings.Contains(e.Error.Message, "line 3: ") {
			t.Errorf("%v: error = %+v", tt.extra, e.Error)
		}
		var left []json.RawMessage
		runJSON(t, noSetup(t), 0, &left, "entries", "--date", date, "--json")
		if len(left) != tt.wantLeft {
			t.Errorf("%v: %d entries left, want %d", tt.extra, len(left), tt.wantLeft)
		}
		// Clean up for the next round.
		for range left {
			var all []struct{ ID int64 }
			runJSON(t, noSetup(t), 0, &all, "entries", "--date", date, "--json")
			runJSON(t, noSetup(t), 0, nil, "entries", "delete", fmt.Sprint(all[0].ID), "--json")
		}
	}

	t.Setenv("ODOO_WORK_CLI_FAKE_FAIL_CREATE", "x")
	code, out, _ := execute(t, noSetup(t), "entries", "--date", date, "--json")
	if code != 1 || decodeError(t, out).Error.Kind != "config" {
		t.Errorf("bad ODOO_WORK_CLI_FAKE_FAIL_CREATE: exit %d %s", code, out)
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
		{"file and project name", []string{"--file", file, "--project", "Internal"}, "--project cannot be used with them"},
		{"entries and task name", []string{"--entries", lineNoTask, "--task", "Meetings"}, "--task cannot be used with them"},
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
