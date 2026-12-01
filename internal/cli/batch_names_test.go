package cli

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/output/outputtest"
)

// The data of aliasSetup: projects 1 "Demo Project Alpha", 2 "Demo Project
// Beta", 3 "Internal (fake)"; tasks 11 "Alpha: Design", 12 "Alpha:
// Implementation", 21 "Beta: Support", 31 "Meetings"; aliases go4 = 2,
// standup = 3/31.

type namedProposal struct {
	Line       int                `json:"line"`
	ProjectID  *int64             `json:"project_id"`
	TaskID     *int64             `json:"task_id"`
	ResolvedBy *output.ResolvedBy `json:"resolved_by"`
}

func (p namedProposal) target() [2]int64 {
	return booked{ProjectID: p.ProjectID, TaskID: p.TaskID}.target()
}

func methods(r *output.ResolvedBy) [2]string {
	var out [2]string
	if r == nil {
		return out
	}
	for i, p := range []*string{r.Project, r.Task} {
		if p != nil {
			out[i] = *p
		}
	}
	return out
}

func TestEntriesAddBatch_Names(t *testing.T) {
	lines := []string{
		`{"date":"2026-05-04","project":"alpha","task":"design","hours":1,"description":"names"}`,
		`{"date":"2026-05-04","project":"standup","hours":"0:15","description":"project/task alias"}`,
		`{"date":"2026-05-04","project_id":2,"task":"support","hours":1,"description":"id and task name"}`,
		`{"date":"2026-05-04","task":"standup","hours":"0:15","description":"task alias alone"}`,
		`{"date":"2026-05-04","project":"go4","task_id":21,"hours":1,"description":"alias and task id"}`,
		`{"date":"2026-05-04","project_id":1,"task_id":12,"hours":1,"description":"ids"}`,
	}
	want := []struct {
		target [2]int64
		by     [2]string
	}{
		{[2]int64{1, 11}, [2]string{"substring", "substring"}},
		{[2]int64{3, 31}, [2]string{"alias", "alias"}},
		{[2]int64{2, 21}, [2]string{"id", "substring"}},
		{[2]int64{3, 31}, [2]string{"alias", "alias"}},
		{[2]int64{2, 21}, [2]string{"alias", "id"}},
		{[2]int64{1, 12}, [2]string{"id", "id"}},
	}

	setup := aliasSetup(t)
	code, out, stderr := execute(t, setup, "entries", "add", "--file", batchFile(t, lines...), "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	outputtest.AssertObject(t, output.SchemaEntryBatchDryRun, out)
	var dry struct {
		Entries []namedProposal `json:"entries"`
	}
	if err := json.Unmarshal(out, &dry); err != nil {
		t.Fatal(err)
	}
	if len(dry.Entries) != len(want) {
		t.Fatalf("got %d proposals: %s", len(dry.Entries), out)
	}
	for i, p := range dry.Entries {
		if p.target() != want[i].target || methods(p.ResolvedBy) != want[i].by {
			t.Errorf("line %d: target %v by %v, want %v by %v", p.Line, p.target(), methods(p.ResolvedBy), want[i].target, want[i].by)
		}
	}

	// The write books the same targets and says how they were resolved.
	code, out, stderr = execute(t, setup, "entries", "add", "--file", batchFile(t, lines...), "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	outputtest.AssertList(t, output.SchemaEntry, out)
	var created []namedProposal
	if err := json.Unmarshal(out, &created); err != nil {
		t.Fatal(err)
	}
	for i, e := range created {
		if e.target() != want[i].target || methods(e.ResolvedBy) != want[i].by {
			t.Errorf("entry %d: target %v by %v, want %v by %v", i+1, e.target(), methods(e.ResolvedBy), want[i].target, want[i].by)
		}
	}
}

func TestEntriesAddBatch_NamesTable(t *testing.T) {
	code, out, stderr := execute(t, aliasSetup(t), "entries", "add", "--dry-run", "--entries",
		`{"date":"2026-05-04","project":"standup","hours":"0:15","description":"Daily"}`)
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	if !strings.Contains(string(out), "Line 1: 2026-05-04  0:15  Internal (fake) (3), by alias / Meetings (31), by alias  Daily\n") {
		t.Errorf("no resolved line:\n%s", out)
	}
}

// not_found and ambiguous come per line, with the other errors, in one
// round; nothing is written.
func TestEntriesAddBatch_NameErrorsInOneRound(t *testing.T) {
	file := batchFile(t,
		`{"date":"2026-05-04","project":"nowhere","hours":1,"description":"unknown project"}`,
		`{"date":"2026-05-04","project":"demo","hours":1,"description":"ambiguous project"}`,
		`{"date":"2026-05-04","project":"alpha","hours":0,"description":"bad hours"}`,
		`{"date":"2026-05-04","project":"alpha","project_id":1,"hours":1,"description":"both forms"}`,
		`{"date":"2026-05-04","project":"alpha","task":"support","hours":1,"description":"task of another project"}`,
		`{"date":"2026-05-04","task":"design","hours":1,"description":"task name without project"}`,
		`{"date":"2026-05-04","project":"internal","hours":1,"description":"fine"}`,
	)
	setup := aliasSetup(t)
	code, out, _ := execute(t, setup, "entries", "add", "--file", file, "--json")
	if code != 1 {
		t.Fatalf("exit %d: %s", code, out)
	}
	e := decodeError(t, out)
	if e.Error.Kind != "validation" || !strings.HasPrefix(e.Error.Message, "6 of 7 lines are invalid; nothing was written:") {
		t.Errorf("error = %+v", e.Error)
	}
	wantKinds := []apperr.Kind{apperr.KindNotFound, apperr.KindAmbiguous, apperr.KindValidation,
		apperr.KindValidation, apperr.KindNotFound, apperr.KindValidation}
	if got := detailLines(e.Error.Details); !reflect.DeepEqual(got, []int{1, 2, 3, 4, 5, 6}) {
		t.Fatalf("lines = %v: %s", got, out)
	}
	for i, d := range e.Error.Details {
		if d.Kind != wantKinds[i] {
			t.Errorf("line %d: kind %q, want %q (%s)", d.Line, d.Kind, wantKinds[i], d.Message)
		}
	}
	var ids []int64
	for _, c := range e.Error.Details[1].Candidates {
		ids = append(ids, c.ID)
	}
	if !reflect.DeepEqual(ids, []int64{1, 2}) {
		t.Errorf("candidates of line 2 = %v", ids)
	}

	// Nothing was written.
	_, out, _ = execute(t, setup, "entries", "--date", "2026-05-04", "--json")
	if strings.TrimSpace(string(out)) != "[]" {
		t.Errorf("entries were written: %s", out)
	}
}

func TestEntriesImport_MappingByName(t *testing.T) {
	useFakeBackend(t)
	cfg := mappingFile(t, `[aliases]
dev = "1/11"

[[mapping]]
category = "Category A"
project = "dev"

[[mapping]]
category = "Category B"
project = "beta"
task = "support"
`)
	var res struct {
		Entries []namedProposal `json:"entries"`
	}
	runJSON(t, noSetup(t), 0, &res, "--config", cfg, "entries", "import", "--worktime", worktimeSample, "--dry-run", "--json")
	want := [][2]int64{{1, 11}, {2, 21}, {1, 11}}
	if len(res.Entries) != len(want) {
		t.Fatalf("got %+v", res.Entries)
	}
	for i, p := range res.Entries {
		if p.target() != want[i] {
			t.Errorf("line %d: %v, want %v", p.Line, p.target(), want[i])
		}
	}
	if by := methods(res.Entries[1].ResolvedBy); by != [2]string{"substring", "substring"} {
		t.Errorf("resolved_by of line 2 = %v", by)
	}

	// --emit-batch keeps the names, for entries add --file to resolve.
	code, out, stderr := execute(t, noSetup(t), "--config", cfg, "entries", "import", "--worktime", worktimeSample, "--emit-batch")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	if first := strings.SplitN(string(out), "\n", 2)[0]; first != `{"date":"2026-04-09","project":"dev","hours":"1:45","description":"project-one: Fix the importer (#31)"}` {
		t.Errorf("first line = %s", first)
	}
}

func TestEntriesImport_AmbiguousMappingFails(t *testing.T) {
	useFakeBackend(t)
	cfg := mappingFile(t, "[[mapping]]\ncategory = \"Category A\"\nproject = \"demo\"\n[[mapping]]\ncategory = \"Category B\"\nproject_id = 2\n")
	code, out, _ := execute(t, noSetup(t), "--config", cfg, "entries", "import", "--worktime", worktimeSample, "--json")
	if code != 1 {
		t.Fatalf("exit %d: %s", code, out)
	}
	e := decodeError(t, out)
	if len(e.Error.Details) != 2 || e.Error.Details[0].Kind != apperr.KindAmbiguous || e.Error.Details[1].Kind != apperr.KindAmbiguous {
		t.Errorf("details = %+v", e.Error.Details)
	}
}
