// Package resolve turns what a user types for a project or task (an ID, a
// [aliases] name or part of a name) into Odoo IDs.
//
// A reference is resolved in this order:
//
//  1. A number is an ID. Nothing is looked up; Odoo rejects an unknown ID
//     on write.
//  2. An alias of the configuration, ignoring case.
//  3. A name, ignoring case: the one record named exactly so, else the one
//     whose name contains the text. No match is not_found, several are
//     ambiguous and listed as candidates.
//
// Tasks are matched within one project. Names are matched against the
// lists with the configured filters, as the projects and tasks commands
// show them; IDs and aliases are not restricted by filters.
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
}

// Target is a resolved booking target; 0 means the query does not
// determine that ID.
type Target struct {
	ProjectID, TaskID int64
}

// Resolver resolves queries. It lists projects, and the tasks of a
// project, at most once, so one Resolver serves many queries. It is not
// safe for concurrent use.
type Resolver struct {
	client   Client
	aliases  config.Aliases
	projects []record
	tasks    map[int64][]record
}

type record = apperr.Candidate

// New returns a Resolver.
//
// :param client: lists projects and tasks; used only for names
// :param aliases: the configured aliases, may be nil
// :returns: the resolver
func New(client Client, aliases config.Aliases) *Resolver {
	return &Resolver{client: client, aliases: aliases, tasks: map[int64][]record{}}
}

// Lookup resolves a reference that needs no list: a number, as
// Target.ProjectID, or an alias. Callers resolving a task read a number as
// the task ID.
//
// :param aliases: the configured aliases
// :param ref: the reference
// :returns: the target, and false if ref is a name
func Lookup(aliases config.Aliases, ref string) (Target, bool) {
	ref = strings.TrimSpace(ref)
	if id, ok := number(ref); ok {
		return Target{ProjectID: id}, true
	}
	return alias(aliases, ref)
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
		return Target{TaskID: id}, true
	}
	t, ok := alias(aliases, ref)
	if !ok || t.TaskID == 0 {
		return Target{}, false
	}
	return t, true
}

func alias(aliases config.Aliases, ref string) (Target, bool) {
	for name, target := range aliases {
		if !strings.EqualFold(name, ref) {
			continue
		}
		// An invalid target (rejected by config.CheckAliases at load) is
		// not an alias.
		project, task, err := config.ParseAliasTarget(target)
		return Target{ProjectID: project, TaskID: task}, err == nil
	}
	return Target{}, false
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
	if q.Project != "" {
		p, err := r.project(q.Project)
		if err != nil {
			return Target{}, err
		}
		t.ProjectID = p.ProjectID
		if q.Task == "" && q.TaskID == 0 {
			t.TaskID = p.TaskID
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

func (r *Resolver) project(ref string) (Target, error) {
	ref, err := clean("project", ref)
	if err != nil {
		return Target{}, err
	}
	if t, ok := Lookup(r.aliases, ref); ok {
		return t, nil
	}
	if r.projects == nil {
		list, err := r.client.ListProjects()
		if err != nil {
			return Target{}, err
		}
		r.projects = make([]record, 0, len(list))
		for _, p := range list {
			r.projects = append(r.projects, record{ID: p.ID, Name: p.Name})
		}
	}
	id, err := match(r.projects, ref, "project", "project")
	return Target{ProjectID: id}, err
}

// task adds the task ref to t, which holds the project of the query.
func (r *Resolver) task(t Target, ref string, defaultProject int64) (Target, error) {
	ref, err := clean("task", ref)
	if err != nil {
		return Target{}, err
	}
	if a, ok := LookupTask(r.aliases, ref); ok {
		if a.ProjectID == 0 { // a task ID
			t.TaskID = a.TaskID
			return t, nil
		}
		if t.ProjectID != 0 && t.ProjectID != a.ProjectID {
			return Target{}, apperr.New(apperr.KindValidation,
				"task alias %q belongs to project %d, not to project %d", ref, a.ProjectID, t.ProjectID)
		}
		return a, nil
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
			list = append(list, record{ID: task.ID, Name: task.Name})
		}
		r.tasks[t.ProjectID] = list
	}
	t.TaskID, err = match(list, ref, "task", fmt.Sprintf("task of project %d", t.ProjectID))
	if err != nil {
		return Target{}, err
	}
	return t, nil
}

// match returns the ID of the one record ref names.
func match(records []record, ref, what, scope string) (int64, error) {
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
	found := partial
	if len(exact) > 0 {
		found = exact
	}
	switch len(found) {
	case 0:
		return 0, apperr.New(apperr.KindNotFound, "no %s matches %q", scope, ref)
	case 1:
		return found[0].ID, nil
	}
	shown := found[:min(len(found), MaxCandidates)]
	parts := make([]string, len(shown))
	for i, c := range shown {
		parts[i] = fmt.Sprintf("%d %s", c.ID, c.Name)
	}
	list := strings.Join(parts, ", ")
	if rest := len(found) - len(shown); rest > 0 {
		list += fmt.Sprintf(" and %d more", rest)
	}
	e := apperr.New(apperr.KindAmbiguous, "%s %q is ambiguous: %d matches: %s", what, ref, len(found), list)
	e.Candidates = shown
	return 0, e
}
