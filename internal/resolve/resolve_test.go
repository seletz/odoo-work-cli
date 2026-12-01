package resolve_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/resolve"
)

type stub struct {
	err          error
	projectCalls int
	taskCalls    []int64
}

func (s *stub) ListProjects() ([]odoo.ProjectInfo, error) {
	s.projectCalls++
	return []odoo.ProjectInfo{
		{ID: 1, Name: "Demo Alpha", Customer: "Zeta"},
		{ID: 2, Name: "Demo Beta"},
		{ID: 3, Name: "Meetings"},
		{ID: 4, Name: "Team Meetings"},
		{ID: 5, Name: "Twin"},
		{ID: 6, Name: "twin"},
	}, s.err
}

func (s *stub) ListTasks(projectID int64) ([]odoo.TaskInfo, error) {
	s.taskCalls = append(s.taskCalls, projectID)
	all := map[int64][]odoo.TaskInfo{
		1: {{ID: 11, Name: "Design", ProjectID: 1}, {ID: 12, Name: "Design Review", ProjectID: 1}, {ID: 13, Name: "Build", ProjectID: 1}},
		2: {{ID: 21, Name: "Support", ProjectID: 2}},
	}
	return all[projectID], s.err
}

var aliases = map[string]string{"go4": "69", "InfoMeeting": "69/928"}

func TestResolve(t *testing.T) {
	type q = resolve.Query
	type tg = resolve.Target
	tests := []struct {
		name       string
		query      q
		want       tg
		kind       apperr.Kind
		msg        string
		candidates []int64
	}{
		{name: "empty query", query: q{}, want: tg{}},
		{name: "ids pass through", query: q{ProjectID: 7, TaskID: 8}, want: tg{ProjectID: 7, TaskID: 8}},
		{name: "numeric refs are ids", query: q{Project: "99", Task: "100"}, want: tg{ProjectID: 99, TaskID: 100}},
		{name: "numeric task without project", query: q{Task: "100"}, want: tg{TaskID: 100}},
		{name: "unique substring, case-insensitive", query: q{Project: "alpha"}, want: tg{ProjectID: 1}},
		{name: "surrounding space ignored", query: q{Project: " beta "}, want: tg{ProjectID: 2}},
		{name: "exact name wins over substring", query: q{Project: "meetings"}, want: tg{ProjectID: 3}},
		{name: "task within the project", query: q{Project: "alpha", Task: "build"}, want: tg{ProjectID: 1, TaskID: 13}},
		{name: "exact task name wins", query: q{Project: "1", Task: "design"}, want: tg{ProjectID: 1, TaskID: 11}},
		{name: "task name with project id", query: q{ProjectID: 2, Task: "supp"}, want: tg{ProjectID: 2, TaskID: 21}},
		{name: "task name with default project", query: q{Task: "build", DefaultProjectID: 1}, want: tg{ProjectID: 1, TaskID: 13}},
		{name: "explicit project beats default", query: q{ProjectID: 2, Task: "supp", DefaultProjectID: 1}, want: tg{ProjectID: 2, TaskID: 21}},
		{name: "default project is not reported for a numeric task", query: q{Task: "13", DefaultProjectID: 1}, want: tg{TaskID: 13}},
		{name: "project name with task id", query: q{Project: "beta", TaskID: 21}, want: tg{ProjectID: 2, TaskID: 21}},
		{name: "alias to project", query: q{Project: "go4"}, want: tg{ProjectID: 69}},
		{name: "alias to project and task, case-insensitive", query: q{Project: "infomeeting"}, want: tg{ProjectID: 69, TaskID: 928}},
		{name: "explicit task name beats alias task", query: q{Project: "infomeeting", Task: "5"}, want: tg{ProjectID: 69, TaskID: 5}},
		{name: "explicit task id beats alias task", query: q{Project: "infomeeting", TaskID: 5}, want: tg{ProjectID: 69, TaskID: 5}},
		{name: "task alias brings its project", query: q{Task: "infomeeting"}, want: tg{ProjectID: 69, TaskID: 928}},
		{name: "task alias with matching project", query: q{Project: "go4", Task: "infomeeting"}, want: tg{ProjectID: 69, TaskID: 928}},
		{name: "task alias of another project", query: q{ProjectID: 1, Task: "infomeeting"}, kind: apperr.KindValidation, msg: "project 69"},
		{name: "project-only alias is no task alias", query: q{ProjectID: 1, Task: "go4"}, kind: apperr.KindNotFound},
		{name: "customer is not matched", query: q{Project: "zeta"}, kind: apperr.KindNotFound, msg: `no project matches "zeta"`},
		{name: "unknown task", query: q{Project: "beta", Task: "build"}, kind: apperr.KindNotFound, msg: `no task of project 2 matches "build"`},
		{name: "ambiguous project", query: q{Project: "demo"}, kind: apperr.KindAmbiguous, msg: "1 Demo Alpha", candidates: []int64{1, 2}},
		{name: "ambiguous exact names", query: q{Project: "twin"}, kind: apperr.KindAmbiguous, candidates: []int64{5, 6}},
		{name: "ambiguous task", query: q{Project: "alpha", Task: "des gn"}, kind: apperr.KindNotFound},
		{name: "ambiguous task substring", query: q{Project: "alpha", Task: "desig"}, kind: apperr.KindAmbiguous, candidates: []int64{11, 12}},
		{name: "task name needs a project", query: q{Task: "build"}, kind: apperr.KindValidation, msg: "needs a project"},
		{name: "zero is no id", query: q{Project: "0"}, kind: apperr.KindValidation},
		{name: "negative is no id", query: q{Task: "-3"}, kind: apperr.KindValidation},
		{name: "blank ref", query: q{Project: "  "}, kind: apperr.KindValidation},
		{name: "project ref and id", query: q{Project: "alpha", ProjectID: 1}, kind: apperr.KindValidation},
		{name: "task ref and id", query: q{Task: "1", TaskID: 1}, kind: apperr.KindValidation},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolve.New(&stub{}, aliases).Resolve(tt.query)
			if tt.kind == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got != tt.want {
					t.Errorf("target = %+v, want %+v", got, tt.want)
				}
				return
			}
			if err == nil {
				t.Fatalf("no error, got %+v", got)
			}
			if k := apperr.KindOf(err); k != tt.kind {
				t.Errorf("kind = %q, want %q (%v)", k, tt.kind, err)
			}
			if !strings.Contains(err.Error(), tt.msg) {
				t.Errorf("message %q lacks %q", err, tt.msg)
			}
			var ids []int64
			for _, c := range apperr.CandidatesOf(err) {
				ids = append(ids, c.ID)
			}
			if !reflect.DeepEqual(ids, tt.candidates) {
				t.Errorf("candidates = %v, want %v", ids, tt.candidates)
			}
		})
	}
}

// Numbers and aliases need no lookup; names are listed once per resolver,
// so resolving many lines (a batch) costs one call per list.
func TestResolve_ListsLazilyAndOnce(t *testing.T) {
	s := &stub{}
	r := resolve.New(s, aliases)
	for _, q := range []resolve.Query{{Project: "69", Task: "1"}, {Project: "infomeeting"}} {
		if _, err := r.Resolve(q); err != nil {
			t.Fatal(err)
		}
	}
	if s.projectCalls != 0 || len(s.taskCalls) != 0 {
		t.Fatalf("listed without names: %d, %v", s.projectCalls, s.taskCalls)
	}
	for range 3 {
		if _, err := r.Resolve(resolve.Query{Project: "alpha", Task: "build"}); err != nil {
			t.Fatal(err)
		}
	}
	if s.projectCalls != 1 || !reflect.DeepEqual(s.taskCalls, []int64{1}) {
		t.Errorf("calls = %d projects, tasks %v; want 1 and [1]", s.projectCalls, s.taskCalls)
	}
}

func TestResolve_ClientErrorPassesThrough(t *testing.T) {
	boom := errors.New("boom")
	for _, q := range []resolve.Query{{Project: "alpha"}, {ProjectID: 1, Task: "build"}} {
		if _, err := resolve.New(&stub{err: boom}, nil).Resolve(q); !errors.Is(err, boom) {
			t.Errorf("%+v: err = %v, want boom", q, err)
		}
	}
}

// Lookup is the part of the resolver the list filters use: numbers and
// aliases name IDs, everything else stays a name.
func TestLookup(t *testing.T) {
	tests := []struct {
		in   string
		want resolve.Target
		ok   bool
	}{
		{"42", resolve.Target{ProjectID: 42}, true},
		{"infomeeting", resolve.Target{ProjectID: 69, TaskID: 928}, true},
		{"alpha", resolve.Target{}, false},
	}
	for _, tt := range tests {
		got, ok := resolve.Lookup(aliases, tt.in)
		if ok != tt.ok || got != tt.want {
			t.Errorf("Lookup(%q) = %+v, %v", tt.in, got, ok)
		}
	}
}

func TestAmbiguous_ManyCandidatesAreCapped(t *testing.T) {
	_, err := resolve.New(many{}, nil).Resolve(resolve.Query{Project: "p"})
	if n := len(apperr.CandidatesOf(err)); n != resolve.MaxCandidates {
		t.Fatalf("candidates = %d, want %d", n, resolve.MaxCandidates)
	}
	if !strings.Contains(err.Error(), "40 matches") || !strings.Contains(err.Error(), "more") {
		t.Errorf("message = %q", err)
	}
}

type many struct{}

func (many) ListProjects() (out []odoo.ProjectInfo, _ error) {
	for i := range 40 {
		out = append(out, odoo.ProjectInfo{ID: int64(i + 1), Name: "P"})
	}
	return out, nil
}

func (many) ListTasks(int64) ([]odoo.TaskInfo, error) { return nil, nil }

// LookupTask reads a number as a task ID and only takes aliases with a task.
func TestLookupTask(t *testing.T) {
	tests := []struct {
		in   string
		want resolve.Target
		ok   bool
	}{
		{"42", resolve.Target{TaskID: 42}, true},
		{"InfoMeeting", resolve.Target{ProjectID: 69, TaskID: 928}, true},
		{"go4", resolve.Target{}, false},
		{"build", resolve.Target{}, false},
		{"", resolve.Target{}, false},
	}
	for _, tt := range tests {
		got, ok := resolve.LookupTask(aliases, tt.in)
		if ok != tt.ok || got != tt.want {
			t.Errorf("LookupTask(%q) = %+v, %v", tt.in, got, ok)
		}
	}
}
