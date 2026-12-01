package cli

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/seletz/odoo-work-cli/internal/config"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/odoo/fake"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/output/outputtest"
)

// aliasSetup is the fake backend's data with aliases configured: the fake
// backend itself reads no config. Fake data: projects 1 "Demo Project
// Alpha", 2 "Demo Project Beta", 3 "Internal (fake)"; tasks 11 "Alpha:
// Design", 12 "Alpha: Implementation", 21 "Beta: Support", 31 "Meetings".
func aliasSetup(t *testing.T) setupFunc {
	t.Helper()
	state := useFakeBackend(t)
	t.Setenv("ODOO_WORK_CLI_BACKEND", "")
	return func(string, config.Needs) (*config.Config, odoo.Client, error) {
		client, err := fake.Open(state, time.Now)
		cfg := &config.Config{Aliases: config.Aliases{"go4": "2", "standup": "3/31"}}
		return cfg, client, err
	}
}

type booked struct {
	ID        int64  `json:"id"`
	ProjectID *int64 `json:"project_id"`
	TaskID    *int64 `json:"task_id"`
}

func (b booked) target() [2]int64 {
	var out [2]int64
	for i, p := range []*int64{b.ProjectID, b.TaskID} {
		if p != nil {
			out[i] = *p
		}
	}
	return out
}

type failure struct {
	Error struct {
		Kind       string `json:"kind"`
		Message    string `json:"message"`
		Candidates []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"candidates"`
	} `json:"error"`
}

func (f failure) candidateIDs() []int64 {
	var out []int64
	for _, c := range f.Error.Candidates {
		out = append(out, c.ID)
	}
	return out
}

func TestResolve_EntriesAdd(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want [2]int64
	}{
		{"names", []string{"--project", "alpha", "--task", "design"}, [2]int64{1, 11}},
		{"ids", []string{"--project", "1", "--task", "12"}, [2]int64{1, 12}},
		{"project name only", []string{"--project", "internal"}, [2]int64{3, 0}},
		{"project alias", []string{"--project", "go4"}, [2]int64{2, 0}},
		{"project/task alias", []string{"--project", "standup"}, [2]int64{3, 31}},
		{"task alias alone", []string{"--task", "standup"}, [2]int64{3, 31}},
		{"project id flag, task name", []string{"--project-id", "1", "--task", "implement"}, [2]int64{1, 12}},
		{"project name, task id flag", []string{"--project", "beta", "--task-id", "21"}, [2]int64{2, 21}},
	}
	for _, tt := range tests {
		for _, dry := range []bool{true, false} {
			t.Run(tt.name, func(t *testing.T) {
				setup := aliasSetup(t)
				args := append([]string{"entries", "add", "--date", "2026-01-07", "--hours", "1", "--description", "x", "--json"}, tt.args...)
				if dry {
					args = append(args, "--dry-run")
				}
				var got booked
				runJSON(t, setup, 0, &got, args...)
				if got.target() != tt.want {
					t.Errorf("dry %v: target = %v, want %v", dry, got.target(), tt.want)
				}
			})
		}
	}
}

func TestResolve_Failures(t *testing.T) {
	add := []string{"entries", "add", "--date", "2026-01-07", "--hours", "1", "--description", "x"}
	with := func(extra ...string) []string { return append(append([]string{}, add...), extra...) }
	tests := []struct {
		name       string
		args       []string
		kind       string
		msg        string
		candidates []int64
	}{
		{"ambiguous project", with("--project", "demo"), "ambiguous", "Demo Project Beta", []int64{1, 2}},
		{"ambiguous task", with("--project", "alpha", "--task", "alpha"), "ambiguous", "", []int64{11, 12}},
		{"unknown project", with("--project", "nope"), "not_found", `"nope"`, nil},
		{"unknown task", with("--project", "alpha", "--task", "support"), "not_found", `"support"`, nil},
		{"task name without project", with("--task", "design"), "validation", "needs a project", nil},
		{"task alias of another project", with("--project", "alpha", "--task", "standup"), "validation", "", nil},
		{"update ambiguous", []string{"entries", "update", "1000", "--project", "demo"}, "ambiguous", "", []int64{1, 2}},
		{"update missing entry first", []string{"entries", "update", "5", "--project", "demo"}, "not_found", "", nil},
		{"tasks ambiguous", []string{"tasks", "--project", "demo"}, "ambiguous", "", []int64{1, 2}},
		{"tasks positional unknown", []string{"tasks", "nope"}, "not_found", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup := aliasSetup(t)
			var before, after []booked
			runJSON(t, setup, 0, &before, "entries", "--week", "2026-W02", "--json")
			var env failure
			code, out, _ := execute(t, setup, append(tt.args, "--json")...)
			if code != 1 {
				t.Fatalf("exit %d: %s", code, out)
			}
			outputtest.AssertObject(t, output.SchemaError, out)
			if err := json.Unmarshal(out, &env); err != nil {
				t.Fatal(err)
			}
			if env.Error.Kind != tt.kind || !strings.Contains(env.Error.Message, tt.msg) {
				t.Errorf("error = %+v, want %s %q", env.Error, tt.kind, tt.msg)
			}
			if !reflect.DeepEqual(env.candidateIDs(), tt.candidates) {
				t.Errorf("candidates = %v, want %v", env.candidateIDs(), tt.candidates)
			}
			runJSON(t, setup, 0, &after, "entries", "--week", "2026-W02", "--json")
			if len(after) != len(before) {
				t.Errorf("wrote despite the error: %v", after)
			}
		})
	}
}

// Input errors are reported before config, secrets or a connection.
func TestResolve_InvalidInputNeedsNoConnection(t *testing.T) {
	add := []string{"entries", "add", "--hours", "1", "--description", "x"}
	tests := []struct {
		name string
		args []string
	}{
		{"neither project nor task", add},
		{"blank project", append(add[:len(add):len(add)], "--project", " ")},
		{"empty project", append(add[:len(add):len(add)], "--project", "")},
		{"empty task", append(add[:len(add):len(add)], "--project-id", "1", "--task", "")},
		{"project and project-id", append(add[:len(add):len(add)], "--project", "a", "--project-id", "1")},
		{"task and task-id", append(add[:len(add):len(add)], "--task", "a", "--task-id", "1")},
		{"bad hours with names", []string{"entries", "add", "--project", "a", "--hours", "x", "--description", "x"}},
		{"bad date with names", append(add[:len(add):len(add)], "--project", "a", "--date", "today")},
		{"no description with names", []string{"entries", "add", "--project", "a", "--hours", "1", "--description", ""}},
		{"update empty project", []string{"entries", "update", "1", "--project", ""}},
		{"update project and project-id", []string{"entries", "update", "1", "--project", "a", "--project-id", "1"}},
		{"tasks positional and flag", []string{"tasks", "1", "--project", "1"}},
		{"tasks empty flag", []string{"tasks", "--project", ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("ODOO_WORK_CLI_BACKEND", "")
			var env failure
			runJSON(t, noSetup(t), 1, &env, append(tt.args, "--json")...)
			if env.Error.Kind != "validation" {
				t.Errorf("error = %+v, want validation", env.Error)
			}
		})
	}
}

func TestResolve_EntriesUpdate(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want [2]int64
	}{
		{"task name in the entry's project", []string{"--task", "implement"}, [2]int64{1, 12}},
		{"project and task names", []string{"--project", "beta", "--task", "support"}, [2]int64{2, 21}},
		{"project/task alias", []string{"--project", "standup"}, [2]int64{3, 31}},
		{"task alias moves the entry", []string{"--task", "standup"}, [2]int64{3, 31}},
		{"numeric task", []string{"--task", "12"}, [2]int64{1, 12}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup := aliasSetup(t)
			var added booked
			runJSON(t, setup, 0, &added, "entries", "add", "--project", "1", "--task", "11",
				"--date", "2026-01-07", "--hours", "1", "--description", "x", "--json")
			for _, dry := range [][]string{{"--dry-run"}, nil} {
				var got booked
				args := append([]string{"entries", "update", jsonID(added.ID), "--json"}, tt.args...)
				runJSON(t, setup, 0, &got, append(args, dry...)...)
				if got.target() != tt.want {
					t.Errorf("%v: target = %v, want %v", dry, got.target(), tt.want)
				}
			}
		})
	}
}

func TestResolve_Tasks(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []int64
	}{
		{"flag with id", []string{"tasks", "--project", "1"}, []int64{11, 12}},
		{"flag with name", []string{"tasks", "--project", "beta"}, []int64{21}},
		{"flag with alias, task part ignored", []string{"tasks", "--project", "standup"}, []int64{31}},
		{"positional name", []string{"tasks", "beta"}, []int64{21}},
		{"with search", []string{"tasks", "--project", "alpha", "--search", "design"}, []int64{11}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []booked
			runJSON(t, aliasSetup(t), 0, &got, append(tt.args, "--json")...)
			var ids []int64
			for _, g := range got {
				ids = append(ids, g.ID)
			}
			if !reflect.DeepEqual(ids, tt.want) {
				t.Errorf("tasks = %v, want %v", ids, tt.want)
			}
		})
	}
}

// The list filters keep their substring match (several matches are fine);
// a number or an alias selects by ID.
func TestResolve_EntriesFilters(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"substring matches several projects", []string{"--project", "demo"}, []string{"alpha task", "beta task"}},
		{"project id", []string{"--project", "2"}, []string{"beta task"}},
		{"project alias", []string{"--project", "go4"}, []string{"beta task"}},
		{"project/task alias", []string{"--project", "standup"}, []string{"meeting"}},
		{"task id", []string{"--task", "11"}, []string{"alpha task"}},
		{"task alias", []string{"--task", "standup"}, []string{"meeting"}},
		{"project alias used as task is a name", []string{"--task", "go4"}, nil},
		{"alias task and other task", []string{"--project", "standup", "--task", "11"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup := aliasSetup(t)
			for _, b := range [][3]string{{"1", "11", "alpha task"}, {"2", "21", "beta task"}, {"3", "31", "meeting"}, {"3", "", "no task"}} {
				args := []string{"entries", "add", "--project", b[0], "--date", "2020-01-07", "--hours", "1", "--description", b[2], "--json"}
				if b[1] != "" {
					args = append(args, "--task", b[1])
				}
				runJSON(t, setup, 0, nil, args...)
			}
			var got []struct {
				Description string `json:"description"`
			}
			runJSON(t, setup, 0, &got, append([]string{"entries", "--date", "2020-01-07", "--json"}, tt.args...)...)
			var names []string
			for _, g := range got {
				names = append(names, g.Description)
			}
			slices.Sort(names)
			if !reflect.DeepEqual(names, tt.want) {
				t.Errorf("entries = %v, want %v", names, tt.want)
			}
		})
	}
}
