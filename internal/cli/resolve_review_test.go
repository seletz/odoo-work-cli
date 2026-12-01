package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/seletz/odoo-work-cli/internal/config"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/odoo/fake"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/output/outputtest"
)

// resolvedBy decodes resolved_by of a written entry: nil when absent, else
// project and task with "-" for null.
func resolvedBy(t *testing.T, out []byte) []string {
	t.Helper()
	var got struct {
		ResolvedBy *struct{ Project, Task *string } `json:"resolved_by"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got.ResolvedBy == nil {
		return nil
	}
	val := func(s *string) string {
		if s == nil {
			return "-"
		}
		return *s
	}
	return []string{val(got.ResolvedBy.Project), val(got.ResolvedBy.Task)}
}

func TestResolvedBy_Entries(t *testing.T) {
	add := []string{"entries", "add", "--date", "2026-01-07", "--hours", "1", "--description", "x"}
	with := func(extra ...string) []string { return append(append([]string{}, add...), extra...) }
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"names", with("--project", "alpha", "--task", "alpha: design"), []string{"substring", "exact"}},
		{"alias", with("--project", "standup"), []string{"alias", "alias"}},
		{"numbers", with("--project", "1", "--task", "11"), []string{"id", "id"}},
		{"id flags", with("--project-id", "1", "--task-id", "11"), []string{"id", "id"}},
		{"id flag, no task", with("--project-id", "1"), []string{"id", "-"}},
		{"task id only", with("--task", "standup"), []string{"alias", "alias"}},
		{"alias, task replaced by none", with("--project", "standup", "--task-id", "0"), []string{"alias", "-"}},
		{"update by task name", []string{"entries", "update", "1000", "--task", "implement"}, []string{"-", "substring"}},
		{"update by id flag", []string{"entries", "update", "1000", "--task-id", "12"}, []string{"-", "id"}},
		{"update without a reference", []string{"entries", "update", "1000", "--hours", "2"}, nil},
	}
	for _, tt := range tests {
		for _, dry := range []bool{true, false} {
			t.Run(tt.name, func(t *testing.T) {
				setup := aliasSetup(t)
				if tt.args[1] == "update" {
					// Entry 1000 must be one of project 1.
					runJSON(t, setup, 0, nil, "entries", "update", "1000", "--project", "1", "--task", "11", "--json")
				}
				args := append(append([]string{}, tt.args...), "--json")
				schema := output.SchemaEntry
				if dry {
					args, schema = append(args, "--dry-run"), output.SchemaEntryDryRun
				}
				code, out, stderr := execute(t, setup, args...)
				if code != 0 {
					t.Fatalf("exit %d: %s %s", code, out, stderr)
				}
				outputtest.AssertObject(t, schema, out)
				if got := resolvedBy(t, out); !reflect.DeepEqual(got, tt.want) {
					t.Errorf("dry %v: resolved_by = %v, want %v", dry, got, tt.want)
				}
			})
		}
	}
}

// Only the written entry says how it was resolved; lists do not.
func TestResolvedBy_NotInLists(t *testing.T) {
	_, out, _ := execute(t, aliasSetup(t), "entries", "--week", "2026-W02", "--json")
	if strings.Contains(string(out), "resolved_by") {
		t.Errorf("list has resolved_by: %s", out)
	}
}

func TestResolvedBy_DryRunTable(t *testing.T) {
	code, out, stderr := execute(t, aliasSetup(t), "entries", "add", "--dry-run", "--hours", "1", "--description", "x",
		"--project", "alpha", "--task", "alpha: design")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{"Demo Project Alpha (1), by substring", "Alpha: Design (11), by exact name"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestDeadAlias(t *testing.T) {
	state := useFakeBackend(t)
	t.Setenv("ODOO_WORK_CLI_BACKEND", "")
	setup := func(string, config.Needs) (*config.Config, odoo.Client, error) {
		client, err := fake.Open(state, time.Now)
		return &config.Config{Aliases: config.Aliases{"foo": "999", "bar": "1/999"}}, client, err
	}
	add := []string{"entries", "add", "--hours", "1", "--description", "x"}
	for _, tt := range []struct {
		args []string
		msg  string
	}{
		{append(add[:len(add):len(add)], "--project", "foo"), `alias "foo" -> project 999 does not exist`},
		{append(add[:len(add):len(add)], "--project", "foo", "--dry-run"), `alias "foo" -> project 999 does not exist`},
		{append(add[:len(add):len(add)], "--task", "bar"), `alias "bar" -> task 999 does not exist in project 1`},
		{[]string{"tasks", "--project", "foo"}, `alias "foo" -> project 999 does not exist`},
		{[]string{"entries", "update", "1000", "--project", "bar"}, `alias "bar" -> task 999`},
	} {
		var env failure
		runJSON(t, setup, 1, &env, append(tt.args, "--json")...)
		if env.Error.Kind != "not_found" || !strings.Contains(env.Error.Message, tt.msg) {
			t.Errorf("%v: %+v, want %q", tt.args, env.Error, tt.msg)
		}
	}
	// tasks only needs the project of an alias: its dead task does not matter.
	var tasks []booked
	runJSON(t, setup, 0, &tasks, "tasks", "--project", "bar", "--json")
	if len(tasks) != 2 {
		t.Errorf("tasks = %+v", tasks)
	}
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The fake backend takes [aliases] from --config and nothing else.
func TestFakeBackend_AliasesFromConfig(t *testing.T) {
	useFakeBackend(t)
	cfg := writeConfig(t, `url = "https://odoo.invalid"
[op_secrets]
api-key = "op://nowhere/odoo/api-key"
[[models.project.filters]]
field = "name"
op = "="
value = "none"
[aliases]
beta = "2/21"
`)
	var got booked
	runJSON(t, noSetup(t), 0, &got, "--config", cfg, "entries", "add", "--project", "beta",
		"--hours", "1", "--description", "x", "--dry-run", "--json")
	if got.target() != [2]int64{2, 21} {
		t.Errorf("target = %v", got.target())
	}
	var projects []booked
	runJSON(t, noSetup(t), 0, &projects, "--config", cfg, "projects", "--json")
	if len(projects) != 3 {
		t.Errorf("projects = %v, want all 3 (filters ignored)", projects)
	}
}

func TestFakeBackend_ConfigErrors(t *testing.T) {
	useFakeBackend(t)
	for name, path := range map[string]string{
		"missing file":   filepath.Join(t.TempDir(), "none.toml"),
		"broken TOML":    writeConfig(t, "[aliases\n"),
		"invalid target": writeConfig(t, "[aliases]\nx = \"y\"\n"),
	} {
		var env failure
		runJSON(t, noSetup(t), 1, &env, "--config", path, "projects", "--json")
		if env.Error.Kind != "config" {
			t.Errorf("%s: %+v, want config", name, env.Error)
		}
	}
}

func TestMCPResolvedBy(t *testing.T) {
	useFakeBackend(t)
	cfg := writeConfig(t, "[aliases]\nstandup = \"3/31\"\n")
	s := newSession(t, []string{"--config=" + cfg}, noSetup(t), false)
	text, isErr := s.call("entries_add", map[string]any{"project": "standup", "hours": 1, "description": "x", "dry_run": true})
	if isErr {
		t.Fatal(text)
	}
	if got := resolvedBy(t, []byte(text)); !reflect.DeepEqual(got, []string{"alias", "alias"}) {
		t.Errorf("resolved_by = %v in %s", got, text)
	}
}
