package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

const skipMapping = "[[mapping]]\ncategory=\"Category A\"\nproject_id=3\n[[mapping]]\ncategory=\"* B\"\nskip=true\n"

const skippedLine = "Skipped (skip = true): 2026-04-09  1:30  Category B\n"

type skippedResult struct {
	Skipped []struct {
		Day      string  `json:"day"`
		Category string  `json:"category"`
		Hours    float64 `json:"hours"`
	} `json:"skipped"`
}

// Skipped time is in the result of a dry run and of a write, never lost
// silently.
func TestEntriesImport_Skipped(t *testing.T) {
	cfg := mappingFile(t, skipMapping)
	args := []string{"--config", cfg, "entries", "import", "--worktime", worktimeSample}
	for _, extra := range [][]string{{"--dry-run"}, nil} {
		fake := populated()
		code, out, stderr := execute(t, fakeSetup(fake), append(append(args, extra...), "--json")...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s %s", extra, code, out, stderr)
		}
		if r := decodeImport[json.RawMessage](t, out); len(r.Entries) != 2 {
			t.Errorf("%v: entries = %s", extra, out)
		}
		var r skippedResult
		if err := json.Unmarshal(out, &r); err != nil {
			t.Fatal(err)
		}
		if len(r.Skipped) != 1 || r.Skipped[0].Day != "2026-04-09" || r.Skipped[0].Category != "Category B" || r.Skipped[0].Hours != 1.5 {
			t.Errorf("%v: skipped = %+v", extra, r.Skipped)
		}

		_, out, _ = execute(t, fakeSetup(populated()), append(args, extra...)...)
		if !strings.Contains(string(out), skippedLine) {
			t.Errorf("%v: output lacks the skipped line:\n%s", extra, out)
		}
	}
}

func TestEntriesImport_NothingSkippedIsAnEmptyList(t *testing.T) {
	_, out, _ := execute(t, fakeSetup(populated()), importArgs(t, "--dry-run", "--json")...)
	var r skippedResult
	if err := json.Unmarshal(out, &r); err != nil || r.Skipped == nil || len(r.Skipped) != 0 {
		t.Errorf("skipped = %s", out)
	}
}

// With --emit-batch standard output is the batch alone.
func TestEntriesImport_EmitBatchReportsSkippedOnStderr(t *testing.T) {
	cfg := mappingFile(t, skipMapping)
	code, out, stderr := execute(t, noSetup(t), "--config", cfg, "entries", "import", "--worktime", worktimeSample, "--emit-batch")
	if code != 0 || strings.Contains(string(out), "Skipped") || strings.Count(string(out), "\n") != 2 {
		t.Errorf("exit %d: %s", code, out)
	}
	if !strings.Contains(stderr, skippedLine) {
		t.Errorf("stderr = %q", stderr)
	}
}
