package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/booking"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/output/outputtest"
)

var worktimeSample = filepath.Join(pkgDir, "../worktime/testdata/worktime.json")

// mappingFile writes a config file with the TOML body and returns its path.
func mappingFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "mapping.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

type importResult[T any] struct {
	DryRun  bool `json:"dry_run"`
	Entries []T  `json:"entries"`
	Days    []struct {
		Date        string  `json:"date"`
		Hours       float64 `json:"hours"`
		BookedHours float64 `json:"booked_hours"`
	} `json:"days"`
	Uncategorized []struct {
		Day      *string `json:"day"`
		Project  string  `json:"project"`
		Category *string `json:"category"`
		Hours    float64 `json:"hours"`
		Text     string  `json:"text"`
		Line     *int    `json:"line"`
	} `json:"uncategorized"`
}

func decodeImport[T any](t *testing.T, out []byte) importResult[T] {
	t.Helper()
	outputtest.AssertObject(t, output.SchemaEntryImport, out)
	var r importResult[T]
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

const uncategorizedWarning = `Warning: uncategorized in total-recall (no [worktime] rule): 2026-04-09  1:30  Category B  "project-two: Review & <docs>" (booked by line 2)`

// The warning comes with the result, is no error, and comes first in the
// human output: the user sees it before anything is written.
func TestEntriesImport_UncategorizedWarning(t *testing.T) {
	for _, extra := range [][]string{{"--dry-run"}, nil} {
		code, out, stderr := execute(t, fakeSetup(populated()), importArgs(t, extra...)...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s %s", extra, code, out, stderr)
		}
		if !strings.HasPrefix(string(out), uncategorizedWarning+"\n") {
			t.Errorf("%v: output does not start with the warning:\n%s", extra, out)
		}

		_, out, _ = execute(t, fakeSetup(populated()), importArgs(t, append(extra, "--json")...)...)
		r := decodeImport[json.RawMessage](t, out)
		if r.DryRun != (extra != nil) || len(r.Uncategorized) != 1 {
			t.Fatalf("%v: result = %s", extra, out)
		}
		u := r.Uncategorized[0]
		if *u.Day != "2026-04-09" || u.Hours != 1.5 || u.Text != "project-two: Review & <docs>" || *u.Line != 2 || u.Project != "Category B" {
			t.Errorf("uncategorized = %s", out)
		}
	}
}

func TestEntriesImport_NoUncategorizedIsAnEmptyList(t *testing.T) {
	_, out, _ := execute(t, fakeSetup(populated()), importArgs(t, "--date", "2026-04-10", "--dry-run", "--json")...)
	if r := decodeImport[json.RawMessage](t, out); r.Uncategorized == nil || len(r.Uncategorized) != 0 {
		t.Errorf("uncategorized = %s", out)
	}
	_, out, _ = execute(t, fakeSetup(populated()), importArgs(t, "--date", "2026-04-10", "--dry-run")...)
	if strings.Contains(string(out), "uncategorized") {
		t.Errorf("warning without cause:\n%s", out)
	}
}

// The dry run of an import is that of a batch: a summary per day, and lines
// that book the same thing are duplicates of each other.
func TestEntriesImport_DryRunDaysAndInFileDuplicates(t *testing.T) {
	report := filepath.Join(t.TempDir(), "w.json")
	if err := os.WriteFile(report, []byte(`{"days":[{"day":"2026-07-14","categories":[
		{"category":"Category A","rounded_seconds":900,"text":"same"},
		{"category":"Also A","rounded_seconds":1800,"text":"same"}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := mappingFile(t, testMapping+"\n[[mapping]]\ncategory = \"Also A\"\nproject_id = 3\ntask_id = 5\n")
	args := []string{"--config", cfg, "entries", "import", "--worktime", report, "--dry-run"}

	code, out, stderr := execute(t, fakeSetup(populated()), append(args, "--json")...)
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	r := decodeImport[struct {
		Line       int               `json:"line"`
		Duplicates []json.RawMessage `json:"duplicates"`
	}](t, out)
	if len(r.Days) != 1 || r.Days[0].Hours != 0.75 || r.Days[0].BookedHours != 1.5 {
		t.Errorf("days = %+v", r.Days)
	}
	if len(r.Entries) != 2 || r.Entries[0].Line != 1 || len(r.Entries[0].Duplicates) != 1 {
		t.Errorf("entries = %s", out)
	}
	_, out, _ = execute(t, fakeSetup(populated()), args...)
	for _, want := range []string{"possible duplicate of line 2", "Per day"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// Every line with an unknown project or task is reported in one round.
func TestEntriesImport_AllLineErrorsAtOnce(t *testing.T) {
	cfg := mappingFile(t, "[[mapping]]\ncategory=\"Category A\"\nproject_id=77\n[[mapping]]\ncategory=\"Category B\"\nproject_id=4\ntask_id=5\n")
	fake := populated()
	code, out, _ := execute(t, fakeSetup(fake), "--config", cfg, "entries", "import", "--worktime", worktimeSample, "--json")
	if code != 1 {
		t.Fatalf("exit %d: %s", code, out)
	}
	assertNoWrites(t, fake)
	if got := detailLines(decodeError(t, out).Error.Details); !reflect.DeepEqual(got, []int{1, 2, 3}) {
		t.Errorf("detail lines = %v", got)
	}
}

// testMapping maps the categories of the sample onto populated().
const testMapping = `
[[mapping]]
category = "Category A"
project_id = 3
task_id = 5

[[mapping]]
category = "Category B"
project_id = 4
`

func importArgs(t *testing.T, extra ...string) []string {
	t.Helper()
	return append([]string{"--config", mappingFile(t, testMapping), "entries", "import", "--worktime", worktimeSample}, extra...)
}

func TestEntriesImport_DryRun(t *testing.T) {
	fake := populated()
	code, out, stderr := execute(t, fakeSetup(fake), importArgs(t, "--dry-run", "--json")...)
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	assertNoWrites(t, fake)
	got := decodeImport[output.BatchProposal](t, out).Entries
	if len(got) != 3 {
		t.Fatalf("got %d proposals, want 3", len(got))
	}
	if *got[0].Task != "Review" || got[0].Hours != 1.75 || got[0].Description != "project-one: Fix the importer (#31)" {
		t.Errorf("line 1 = %+v", got[0])
	}
}

// An imported day goes through the same duplicate check as a batch.
func TestEntriesImport_DryRunTableShowsDuplicates(t *testing.T) {
	fake := populated()
	fake.Timesheets = append(fake.Timesheets, odoo.TimesheetEntry{ID: 30, Date: "2026-04-10", ProjectID: 3, TaskID: 5, Name: "project-one: Release preparation", Hours: 1})
	code, out, stderr := execute(t, fakeSetup(fake), importArgs(t, "--date", "2026-04-10", "--dry-run")...)
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	for _, want := range []string{
		"Dry run: would create 1 entry (0:45); nothing was written.",
		"Line 1: 2026-04-10  0:45  Internal (3) / Review (5)  project-one: Release preparation",
		"possible duplicate of entry 30",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestEntriesImport_Writes(t *testing.T) {
	fake := populated()
	code, out, stderr := execute(t, fakeSetup(fake), importArgs(t, "--date", "2026-04-09", "--json")...)
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	if n := len(decodeImport[output.Entry](t, out).Entries); n != 2 {
		t.Fatalf("got %d entries, want 2", n)
	}
	want := []odoo.TimesheetWriteParams{
		{ProjectID: 3, TaskID: 5, Date: "2026-04-09", Name: "project-one: Fix the importer (#31)", Hours: 1.75},
		{ProjectID: 4, Date: "2026-04-09", Name: "project-two: Review & <docs>", Hours: 1.5},
	}
	if !reflect.DeepEqual(fake.Created, want) {
		t.Errorf("created %+v, want %+v", fake.Created, want)
	}
}

func TestEntriesImport_AllOrNothing(t *testing.T) {
	fake := populated()
	fake.CreateFailAt, fake.CreateErr = 2, apperr.New(apperr.KindConflict, "odoo said no")
	code, out, _ := execute(t, fakeSetup(fake), importArgs(t, "--all-or-nothing", "--json")...)
	if code != 1 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if !reflect.DeepEqual(fake.Deleted, []int64{99}) {
		t.Errorf("deleted = %v, want [99]", fake.Deleted)
	}
}

// --emit-batch prints the lines as `entries add --file` reads them, without
// a connection.
func TestEntriesImport_EmitBatch(t *testing.T) {
	code, out, stderr := execute(t, noSetup(t), importArgs(t, "--emit-batch")...)
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	want := `{"date":"2026-04-09","project_id":3,"task_id":5,"hours":"1:45","description":"project-one: Fix the importer (#31)"}
{"date":"2026-04-09","project_id":4,"hours":"1:30","description":"project-two: Review & <docs>"}
{"date":"2026-04-10","project_id":3,"task_id":5,"hours":"0:45","description":"project-one: Release preparation"}
`
	if string(out) != want {
		t.Errorf("output =\n%s\nwant\n%s", out, want)
	}
	if !strings.Contains(stderr, uncategorizedWarning) {
		t.Errorf("stderr lacks the warning: %q", stderr)
	}
	lines, err := booking.Parse(strings.NewReader(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := booking.Validate(lines); err != nil {
		t.Fatal(err)
	}
}

// Everything that can fail without Odoo fails before a connection (and so
// before a 1Password prompt).
func TestEntriesImport_FailsWithoutConnection(t *testing.T) {
	noText := filepath.Join(t.TempDir(), "w.json")
	if err := os.WriteFile(noText, []byte(`{"days":[{"day":"2026-04-09","categories":[{"category":"Category A","rounded_seconds":900,"text":""}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	good := mappingFile(t, testMapping)
	tests := []struct {
		name   string
		config string
		args   []string
		kind   string
		want   string
	}{
		{"unmapped categories", mappingFile(t, ""), []string{"--worktime", worktimeSample}, "validation", `unmapped categories "Category A", "Category B"`},
		{"unmapped with --emit-batch", mappingFile(t, ""), []string{"--worktime", worktimeSample, "--emit-batch"}, "validation", "unmapped categories"},
		{"bad mapping", mappingFile(t, "[[mapping]]\ncategory=\"A\"\n"), []string{"--worktime", worktimeSample}, "config", "give the project as project or project_id"},
		{"no text", good, []string{"--worktime", noText}, "validation", "line 1: description"},
		{"no text with --emit-batch", good, []string{"--worktime", noText, "--emit-batch"}, "validation", "line 1: description"},
		{"missing file", good, []string{"--worktime", filepath.Join(t.TempDir(), "nope.json")}, "validation", "nope.json"},
		{"no --worktime", good, nil, "validation", `required flag(s) "worktime" not set`},
		{"day not covered", good, []string{"--worktime", worktimeSample, "--date", "2026-05-01"}, "validation", "no day 2026-05-01"},
		{"emit and dry run", good, []string{"--worktime", worktimeSample, "--emit-batch", "--dry-run"}, "validation", "--emit-batch cannot be used with --dry-run"},
		{"emit and all-or-nothing", good, []string{"--worktime", worktimeSample, "--emit-batch", "--all-or-nothing"}, "validation", "--emit-batch cannot be used with --all-or-nothing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The error is read from stderr: --json itself conflicts
			// with --emit-batch. Its kind is checked with --json below.
			args := append([]string{"--config", tt.config, "entries", "import"}, tt.args...)
			code, _, stderr := execute(t, noSetup(t), args...)
			if code != 1 || !strings.Contains(stderr, tt.want) {
				t.Fatalf("exit %d, stderr %q, want %q", code, stderr, tt.want)
			}
			if slices.Contains(tt.args, "--emit-batch") {
				return
			}
			_, out, _ := execute(t, noSetup(t), append(args, "--json")...)
			if e := decodeError(t, out); e.Error.Kind != tt.kind {
				t.Errorf("kind = %q, want %q", e.Error.Kind, tt.kind)
			}
		})
	}
}

// --emit-batch has one output format.
func TestEntriesImport_EmitBatchRejectsJSON(t *testing.T) {
	code, out, _ := execute(t, noSetup(t), importArgs(t, "--emit-batch", "--json")...)
	if code != 1 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if e := decodeError(t, out); e.Error.Kind != "validation" || !strings.Contains(e.Error.Message, "--emit-batch cannot be used with --json") {
		t.Errorf("error = %+v", e.Error)
	}
}

// The fake backend reads no config, but the mapping comes from the files.
func TestEntriesImport_FakeBackendUsesTheFileMapping(t *testing.T) {
	useFakeBackend(t)
	cfg := mappingFile(t, "[[mapping]]\ncategory=\"Category A\"\nproject_id=1\ntask_id=11\n[[mapping]]\ncategory=\"Category B\"\nproject_id=2\n")
	var res struct {
		Entries []idOnly `json:"entries"`
	}
	runJSON(t, noSetup(t), 0, &res, "--config", cfg, "entries", "import", "--worktime", worktimeSample, "--json")
	if len(res.Entries) != 3 {
		t.Fatalf("created %v", res.Entries)
	}
}

func TestMCPImportFlow(t *testing.T) {
	useFakeBackend(t)
	cfg := mappingFile(t, "[[mapping]]\ncategory=\"Category A\"\nproject_id=1\ntask_id=11\n[[mapping]]\ncategory=\"Category B\"\nproject_id=2\n")
	s := newSession(t, []string{"--config=" + cfg}, noSetup(t), false)
	abs, err := filepath.Abs(worktimeSample)
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"worktime": abs, "date": "2026-04-09"}

	var dryRes importResult[mcpEntry]
	s.mustCall("entries_import", withArg(args, "dry_run", true), &dryRes)
	if len(dryRes.Uncategorized) != 1 {
		t.Fatalf("dry run lacks the uncategorized time: %+v", dryRes)
	}
	dry := dryRes.Entries
	if len(dry) != 2 || !dry[0].DryRun || dry[0].ID != nil {
		t.Fatalf("dry run = %+v", dry)
	}
	var res importResult[mcpEntry]
	s.mustCall("entries_import", withArg(args, "all_or_nothing", true), &res)
	created := res.Entries
	if len(created) != 2 || created[0].ID == nil {
		t.Fatalf("created = %+v", created)
	}
	// stdin of the server is the protocol: "-" must not read it.
	text, isErr := s.call("entries_import", map[string]any{"worktime": "-"})
	if !isErr || !strings.Contains(text, "not valid JSON") {
		t.Errorf("worktime - = %v %s", isErr, text)
	}
}

// As for [aliases], the fake backend discovers no config files: a mapping
// counts only from the --config file.
func TestEntriesImport_FakeBackendDiscoversNoMapping(t *testing.T) {
	useFakeBackend(t)
	xdg := t.TempDir()
	if err := os.MkdirAll(filepath.Join(xdg, "odoo-work-cli"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdg, "odoo-work-cli", "config.toml"), []byte(testMapping), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", xdg)
	sample, err := filepath.Abs(worktimeSample)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	code, out, _ := execute(t, noSetup(t), "entries", "import", "--worktime", sample, "--dry-run", "--json")
	if code != 1 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if e := decodeError(t, out); !strings.Contains(e.Error.Message, "unmapped categories") {
		t.Errorf("error = %+v", e.Error)
	}
}
