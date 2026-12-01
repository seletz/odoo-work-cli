package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const templateMapping = "[[mapping]]\ncategory=\"Category A\"\nproject_id=3\ndescription=\"{category}: {text}\"\n[[mapping]]\ncategory=\"Category B\"\nproject_id=3\n"

func descriptions(t *testing.T, out []byte) []string {
	t.Helper()
	var got []string
	for _, e := range decodeImport[struct {
		Description string `json:"description"`
	}](t, out).Entries {
		got = append(got, e.Description)
	}
	return got
}

func TestEntriesImport_DescriptionTemplates(t *testing.T) {
	base := []string{"--config", mappingFile(t, templateMapping), "entries", "import", "--worktime", worktimeSample, "--date", "2026-04-09", "--dry-run", "--json"}
	tests := []struct {
		name  string
		extra []string
		want  string
	}{
		{"per mapping", nil, "Category A: project-one: Fix the importer (#31)|project-two: Review & <docs>"},
		// Category A has its own description, Category B has none.
		{"the flag is for mappings without a description", []string{"--description-template", "{projects}[ ({refs})]"},
			"Category A: project-one: Fix the importer (#31)|Category B"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, stderr := execute(t, fakeSetup(populated()), append(base, tt.extra...)...)
			if code != 0 {
				t.Fatalf("exit %d: %s %s", code, out, stderr)
			}
			if got := strings.Join(descriptions(t, out), "|"); got != tt.want {
				t.Errorf("descriptions = %q, want %q", got, tt.want)
			}
		})
	}
}

// A bad template stops before the worktime is read or a connection made.
func TestEntriesImport_TemplateErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.json")
	tests := []struct {
		name string
		args []string
		kind string
		want string
	}{
		{"flag with an unknown placeholder", importArgs(t, "--description-template", "{title}", "--worktime", missing), "validation",
			`--description-template: unknown placeholder "{title}"`},
		{"flag with a section without a placeholder", importArgs(t, "--description-template", "{text} [x]", "--worktime", missing), "validation",
			`--description-template: the section "[x]" has no placeholder`},
		{"empty flag", importArgs(t, "--description-template", "", "--worktime", missing), "validation", "--description-template: the template must not be blank"},
		{"config", []string{"--config", mappingFile(t, "[[mapping]]\ncategory=\"A\"\nproject_id=1\ndescription=\"{title}\"\n"), "entries", "import", "--worktime", worktimeSample},
			"config", `unknown placeholder "{title}"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup := noSetup(t)
			code, out, _ := execute(t, setup, append(tt.args, "--json")...)
			if code != 1 {
				t.Fatalf("exit %d: %s", code, out)
			}
			if e := decodeError(t, out).Error; e.Kind != tt.kind || !strings.Contains(e.Message, tt.want) {
				t.Errorf("error = %+v, want %s %q", e, tt.kind, tt.want)
			}
		})
	}
}

// A cut description is a warning: in the JSON, first in the table output and
// on standard error with --emit-batch.
func TestEntriesImport_TruncationWarning(t *testing.T) {
	report := filepath.Join(t.TempDir(), "w.json")
	body := `{"days":[{"day":"2026-07-14","categories":[{"category":"Category A","rounded_seconds":900,"text":"` + strings.Repeat("x", 600) + `"}]}]}`
	if err := os.WriteFile(report, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--config", mappingFile(t, testMapping), "entries", "import", "--worktime", report}
	const want = `2026-07-14: line 1: the description of "Category A" was cut from 600 to 500 characters`

	for _, extra := range [][]string{{"--dry-run"}, nil} {
		code, out, stderr := execute(t, fakeSetup(populated()), append(append(args, extra...), "--json")...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s %s", extra, code, out, stderr)
		}
		decodeImport[json.RawMessage](t, out)
		var r bookedResult
		if err := json.Unmarshal(out, &r); err != nil {
			t.Fatal(err)
		}
		// 07-14 is booked already, so there are two warnings.
		if len(r.Warnings) != 2 || r.Warnings[0].Kind != "description_truncated" || r.Warnings[0].Message != want ||
			r.Warnings[0].Line == nil || *r.Warnings[0].Line != 1 || r.Warnings[0].Date != "2026-07-14" || r.Warnings[1].Kind != "already_booked" {
			t.Errorf("%v: warnings = %+v", extra, r.Warnings)
		}

		_, out, _ = execute(t, fakeSetup(populated()), append(args, extra...)...)
		if !strings.HasPrefix(string(out), "Warning: "+want+"\n") || strings.Count(string(out), want) != 1 {
			t.Errorf("%v: output:\n%s", extra, out)
		}
	}
	code, out, stderr := execute(t, noSetup(t), append(args, "--emit-batch")...)
	if code != 0 || strings.Contains(string(out), "Warning") || stderr != "Warning: "+want+"\n" {
		t.Errorf("emit-batch: exit %d, stderr %q", code, stderr)
	}
}

func TestMCPImportDescriptionTemplate(t *testing.T) {
	useFakeBackend(t)
	cfg := mappingFile(t, "[[mapping]]\ncategory=\"Category A\"\nproject_id=1\ntask_id=11\n[[mapping]]\ncategory=\"Category B\"\nskip=true\n")
	s := newSession(t, []string{"--config=" + cfg}, noSetup(t), false)
	abs, err := filepath.Abs(worktimeSample)
	if err != nil {
		t.Fatal(err)
	}
	var res importResult[struct {
		Description string `json:"description"`
	}]
	s.mustCall("entries_import", map[string]any{"worktime": abs, "dry_run": true, "description_template": "{category}"}, &res)
	if len(res.Entries) != 2 || res.Entries[0].Description != "Category A" {
		t.Errorf("entries = %+v", res.Entries)
	}
}
