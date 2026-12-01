// Package resolve turns what a user types for a project or task (an ID, a
// [aliases] name or part of a name) into Odoo IDs.
//
// A reference is resolved in this order:
//
//  1. A number is an ID. Nothing is looked up; Odoo rejects an unknown ID
//     on write.
//  2. An alias of the configuration, ignoring case. An alias therefore wins
//     over a project or task named exactly like it. Its target must exist,
//     else the error (not_found) names the alias.
//  3. A name, ignoring case: the one record named exactly so, else the one
//     whose name contains the text. No match is not_found, several are
//     ambiguous and listed as candidates.
//
// Tasks are matched within one project. Names are matched against the
// lists with the configured filters, as the projects and tasks commands
// show them; IDs and aliases are not restricted by filters. Target.By tells
// which of these rules chose each ID.
package resolve

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/config"
	"github.com/seletz/odoo-work-cli/internal/odoo"
)

// MaxCandidates bounds the candidates of an ambiguous error.
const MaxCandidates = 25

// Client is the part of odoo.Client the resolver needs.
type Client interface {
	ListProjects() ([]odoo.ProjectInfo, error)
	ListTasks(projectID int64) ([]odoo.TaskInfo, error)
	// The unfiltered lists check the targets of aliases.
	ListAllProjects() ([]odoo.ProjectInfo, error)
	ListAllTasks(projectID int64) ([]odoo.TaskInfo, error)
}

// Query is one booking target to resolve. For project and task, give the
// reference text or the ID, not both.
type Query struct {
	// Project and Task are references: ID, alias or name; "" if not given.
	Project, Task string
	// ProjectID and TaskID are IDs already known; 0 if not given.
	ProjectID, TaskID int64
	// DefaultProjectID is the project a task name is matched in when the
	// query names none, e.g. that of the entry being updated.
	DefaultProjectID int64
	// NoTask drops the task of a project alias: the caller wants none, or
	// only the project.
	NoTask bool
}

// Target is a resolved booking target; 0 means the query does not
// determine that ID.
type Target struct {
	ProjectID, TaskID int64
	// By tells how each ID was chosen.
	By How
}

// Method is the rule that turned a reference into an ID.
type Method string

// The methods, in the order they are tried. The string values are part of
// the JSON output (resolved_by).
const (
	ByID        Method = "id"
	ByAlias     Method = "alias"
	ByExact     Method = "exact"
	BySubstring Method = "substring"
)

// How holds the method of the project and of the task; "" when the query
// did not refer to one (a DefaultProjectID is no reference).
type How struct {
	Project, Task Method
}

// Resolver resolves queries. It lists projects, and the tasks of a
// project, at most once, so one Resolver serves many queries. It is not
// safe for concurrent use.
type Resolver struct {
	client   Client
	aliases  config.Aliases
	projects []record
	tasks    map[int64][]record
	// allProjects and allTasks are the unfiltered lists, by ID.
	allProjects map[int64]bool
	allTasks    map[int64]map[int64]bool
}

type record = apperr.Candidate

// New returns a Resolver.
//
// :param client: lists projects and tasks; used only for names
// :param aliases: the configured aliases, may be nil
// :returns: the resolver
func New(client Client, aliases config.Aliases) *Resolver {
	return &Resolver{client: client, aliases: aliases,
		tasks: map[int64][]record{}, allTasks: map[int64]map[int64]bool{}}
}

// Lookup resolves a reference that needs no list: a number, as
// Target.ProjectID, or an alias. Callers resolving a task read a number as
// the task ID. It does not check that the target exists.
//
// :param aliases: the configured aliases
// :param ref: the reference
// :returns: the target, and false if ref is a name
func Lookup(aliases config.Aliases, ref string) (Target, bool) {
	ref = strings.TrimSpace(ref)
	if id, ok := number(ref); ok {
		return Target{ProjectID: id, By: How{Project: ByID}}, true
	}
	_, t, ok := alias(aliases, ref)
	return t, ok
}

// LookupTask is Lookup for a task reference: a number is the task ID, and
// only an alias with a task counts.
//
// :param aliases: the configured aliases
// :param ref: the reference
// :returns: the target, and false if ref is a name
func LookupTask(aliases config.Aliases, ref string) (Target, bool) {
	ref = strings.TrimSpace(ref)
	if id, ok := number(ref); ok {
		return Target{TaskID: id, By: How{Task: ByID}}, true
	}
	_, t, ok := alias(aliases, ref)
	if !ok || t.TaskID == 0 {
		return Target{}, false
	}
	return t, true
}

// alias returns the alias ref names, with its configured name.
func alias(aliases config.Aliases, ref string) (string, Target, bool) {
	for name, target := range aliases {
		if !strings.EqualFold(name, ref) {
			continue
		}
		// An invalid target (rejected by config.CheckAliases at load) is
		// not an alias.
		project, task, err := config.ParseAliasTarget(target)
		t := Target{ProjectID: project, TaskID: task, By: How{Project: ByAlias}}
		if task != 0 {
			t.By.Task = ByAlias
		}
		return name, t, err == nil
	}
	return "", Target{}, false
}

func number(ref string) (int64, bool) {
	id, err := strconv.ParseInt(ref, 10, 64)
	return id, err == nil
}

// Resolve resolves q. A project alias with a task sets both, unless q
// names a task itself. A task alias sets its project too and must agree
// with the project of q. A task name needs a project (from q or
// DefaultProjectID), which the target then carries.
//
// :param q: the query
// :returns: the target; errors are validation, not_found, ambiguous, or
//
//	those of the client
func (r *Resolver) Resolve(q Query) (Target, error) {
	if q.Project != "" && q.ProjectID != 0 {
		return Target{}, apperr.New(apperr.KindValidation, "give the project either by reference or by ID, not both")
	}
	if q.Task != "" && q.TaskID != 0 {
		return Target{}, apperr.New(apperr.KindValidation, "give the task either by reference or by ID, not both")
	}
	t := Target{ProjectID: q.ProjectID, TaskID: q.TaskID}
	if q.ProjectID != 0 {
		t.By.Project = ByID
	}
	if q.TaskID != 0 {
		t.By.Task = ByID
	}
	if q.Project != "" {
		withTask := q.Task == "" && q.TaskID == 0 && !q.NoTask
		p, err := r.project(q.Project, withTask)
		if err != nil {
			return Target{}, err
		}
		t.ProjectID, t.By.Project = p.ProjectID, p.By.Project
		if withTask {
			t.TaskID, t.By.Task = p.TaskID, p.By.Task
		}
	}
	if q.Task != "" {
		return r.task(t, q.Task, q.DefaultProjectID)
	}
	return t, nil
}

// CheckRef rejects a reference that can be neither an ID, an alias nor a
// name, so commands can report it before they connect.
//
// :param what: "project" or "task", for the message
// :param ref: the reference
// :returns: a validation error for a blank text or a number below 1
func CheckRef(what, ref string) error {
	_, err := clean(what, ref)
	return err
}

// clean trims ref and applies CheckRef.
func clean(what, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", apperr.New(apperr.KindValidation, "the %s must not be blank", what)
	}
	if id, ok := number(ref); ok && id <= 0 {
		return "", apperr.New(apperr.KindValidation, "invalid %s ID %q: must be a positive integer", what, ref)
	}
	return ref, nil
}

// project resolves a project reference. withTask says that the task of an
// alias is used too, so it must exist as well.
func (r *Resolver) project(ref string, withTask bool) (Target, error) {
	ref, err := clean("project", ref)
	if err != nil {
		return Target{}, err
	}
	if id, ok := number(ref); ok {
		return Target{ProjectID: id, By: How{Project: ByID}}, nil
	}
	if name, t, ok := alias(r.aliases, ref); ok {
		if !withTask {
			t.TaskID, t.By.Task = 0, ""
		}
		return t, r.checkAlias(name, t)
	}
	if r.projects == nil {
		list, err := r.client.ListProjects()
		if err != nil {
			return Target{}, err
		}
		r.projects = make([]record, 0, len(list))
		for _, p := range list {
			r.projects = append(r.projects, record{ID: p.ID, Name: p.Name, Company: p.Company, CompanyID: p.CompanyID})
		}
	}
	id, by, err := match(r.projects, ref, "project", "project")
	return Target{ProjectID: id, By: How{Project: by}}, err
}

// checkAlias fails, naming the alias, when its project, or its task in
// that project, does not exist. Filters do not apply.
func (r *Resolver) checkAlias(name string, t Target) error {
	if r.allProjects == nil {
		list, err := r.client.ListAllProjects()
		if err != nil {
			return err
		}
		r.allProjects = make(map[int64]bool, len(list))
		for _, p := range list {
			r.allProjects[p.ID] = true
		}
	}
	if !r.allProjects[t.ProjectID] {
		return apperr.New(apperr.KindNotFound, "alias %q -> project %d does not exist", name, t.ProjectID)
	}
	if t.TaskID == 0 {
		return nil
	}
	ids, ok := r.allTasks[t.ProjectID]
	if !ok {
		list, err := r.client.ListAllTasks(t.ProjectID)
		if err != nil {
			return err
		}
		ids = make(map[int64]bool, len(list))
		for _, task := range list {
			ids[task.ID] = task.ProjectID == t.ProjectID
		}
		r.allTasks[t.ProjectID] = ids
	}
	if !ids[t.TaskID] {
		return apperr.New(apperr.KindNotFound, "alias %q -> task %d does not exist in project %d", name, t.TaskID, t.ProjectID)
	}
	return nil
}

// task adds the task ref to t, which holds the project of the query.
func (r *Resolver) task(t Target, ref string, defaultProject int64) (Target, error) {
	ref, err := clean("task", ref)
	if err != nil {
		return Target{}, err
	}
	if id, ok := number(ref); ok {
		t.TaskID, t.By.Task = id, ByID
		return t, nil
	}
	if name, a, ok := alias(r.aliases, ref); ok && a.TaskID != 0 {
		if t.ProjectID != 0 {
			if t.ProjectID != a.ProjectID {
				return Target{}, apperr.New(apperr.KindValidation,
					"task alias %q belongs to project %d, not to project %d", ref, a.ProjectID, t.ProjectID)
			}
			a.By.Project = t.By.Project
		}
		return a, r.checkAlias(name, a)
	}
	if t.ProjectID == 0 {
		t.ProjectID = defaultProject
	}
	if t.ProjectID == 0 {
		return Target{}, apperr.New(apperr.KindValidation,
			"the task name %q needs a project: name the project too, or give the task ID", ref)
	}
	list, ok := r.tasks[t.ProjectID]
	if !ok {
		tasks, err := r.client.ListTasks(t.ProjectID)
		if err != nil {
			return Target{}, err
		}
		for _, task := range tasks {
			list = append(list, record{ID: task.ID, Name: task.Name, Company: task.Company, CompanyID: task.CompanyID})
		}
		r.tasks[t.ProjectID] = list
	}
	t.TaskID, t.By.Task, err = match(list, ref, "task", fmt.Sprintf("task of project %d", t.ProjectID))
	if err != nil {
		return Target{}, err
	}
	return t, nil
}

// match returns the ID of the one record ref names, and how it matched.
func match(records []record, ref, what, scope string) (int64, Method, error) {
	needle := strings.ToLower(ref)
	var exact, partial []record
	for _, c := range records {
		name := strings.ToLower(c.Name)
		if name == needle {
			exact = append(exact, c)
		}
		if strings.Contains(name, needle) {
			partial = append(partial, c)
		}
	}
	found, by := partial, BySubstring
	if len(exact) > 0 {
		found, by = exact, ByExact
	}
	switch len(found) {
	case 0:
		return 0, "", apperr.New(apperr.KindNotFound, "no %s matches %q", scope, ref)
	case 1:
		return found[0].ID, by, nil
	}
	shown := found[:min(len(found), MaxCandidates)]
	parts := make([]string, len(shown))
	for i, c := range shown {
		parts[i] = fmt.Sprintf("%d %s", c.ID, c.Name)
		if c.Company != "" {
			parts[i] += " (" + c.Company + ")"
		}
	}
	list := strings.Join(parts, ", ")
	if rest := len(found) - len(shown); rest > 0 {
		list += fmt.Sprintf(" and %d more", rest)
	}
	e := apperr.New(apperr.KindAmbiguous, "%s %q is ambiguous: %d matches: %s", what, ref, len(found), list)
	e.Candidates = shown
	return 0, "", e
}
