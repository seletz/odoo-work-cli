package entries

import (
	"slices"

	"github.com/seletz/odoo-work-cli/internal/app"
	"github.com/seletz/odoo-work-cli/internal/config"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/resolve"
	"github.com/spf13/cobra"
)

// addRefFlags adds --project and --task, the flags that take a reference
// instead of an ID, to a write command with --project-id and --task-id.
func addRefFlags(cmd *cobra.Command, ops *subOps) {
	cmd.Flags().StringVar(&ops.project, "project", "", "project to book on: `NAME|ID`, a part of the name or an alias")
	cmd.Flags().StringVar(&ops.task, "task", "", "task of the project: `NAME|ID`, a part of the name or an alias")
	cmd.MarkFlagsMutuallyExclusive("project", "project-id")
	cmd.MarkFlagsMutuallyExclusive("task", "task-id")
}

// checkRefs rejects an unusable --project or --task before any connection
// is made.
func checkRefs(cmd *cobra.Command, ops *subOps) error {
	for name, value := range map[string]string{"project": ops.project, "task": ops.task} {
		if !cmd.Flags().Changed(name) {
			continue
		}
		if err := resolve.CheckRef(name, value); err != nil {
			return err
		}
	}
	return nil
}

// resolveRefs resolves --project and --task with the configured aliases.
// IDs given by --project-id and --task-id are part of the query; a
// --task-id also wins over the task of a project alias.
func resolveRefs(cmd *cobra.Command, deps *app.Deps, client odoo.Client, ops *subOps, defaultProject int64) (resolve.Target, error) {
	cfg, err := deps.RequireConfig()
	if err != nil {
		return resolve.Target{}, err
	}
	q := resolve.Query{Project: ops.project, Task: ops.task, DefaultProjectID: defaultProject}
	if cmd.Flags().Changed("project-id") {
		q.ProjectID = ops.projectID
	}
	if cmd.Flags().Changed("task-id") {
		q.TaskID = ops.taskID
	}
	// --task-id 0 asks for no task, not for that of a project alias.
	q.NoTask = cmd.Flags().Changed("task-id")
	target, err := resolve.New(client, cfg.Aliases).Resolve(q)
	if err != nil {
		return resolve.Target{}, err
	}
	if cmd.Flags().Changed("task-id") {
		target.TaskID = ops.taskID
	}
	return target, nil
}

// idFlags is resolved_by when only --project-id and --task-id refer to
// project and task: those need no resolver.
func idFlags(cmd *cobra.Command, ops *subOps) resolve.How {
	var by resolve.How
	if cmd.Flags().Changed("project-id") && ops.projectID != 0 {
		by.Project = resolve.ByID
	}
	if cmd.Flags().Changed("task-id") && ops.taskID != 0 {
		by.Task = resolve.ByID
	}
	return by
}

func resolvedBy(by resolve.How) *output.ResolvedBy {
	return output.NewResolvedBy(string(by.Project), string(by.Task))
}

// applyRefs resolves --project and --task of an update of existing and
// adds the resulting project_id and task_id to fields. The project is
// written when it was named, or when a task alias moves the entry. It
// returns how project and task were resolved.
func applyRefs(cmd *cobra.Command, deps *app.Deps, client odoo.Client, ops *subOps,
	existing odoo.TimesheetEntry, fields map[string]interface{}) (resolve.How, error) {
	if ops.project == "" && ops.task == "" {
		return idFlags(cmd, ops), nil
	}
	target, err := resolveRefs(cmd, deps, client, ops, existing.ProjectID)
	if err != nil {
		return resolve.How{}, err
	}
	named := ops.project != "" || cmd.Flags().Changed("project-id")
	if target.ProjectID != 0 && (named || target.ProjectID != existing.ProjectID) {
		fields["project_id"] = target.ProjectID
	}
	if target.TaskID != 0 || cmd.Flags().Changed("task-id") {
		fields["task_id"] = target.TaskID
	}
	return target.By, nil
}

// filterByRefs handles the references among the --project and --task list
// filters: a number or an alias keeps the entries of those IDs. It returns
// the remaining texts, which filter by name.
func filterByRefs(entries []odoo.TimesheetEntry, aliases config.Aliases, project, task string) ([]odoo.TimesheetEntry, string, string) {
	var projectID int64
	var taskIDs []int64
	if t, ok := resolve.Lookup(aliases, project); ok {
		projectID, project = t.ProjectID, ""
		if t.TaskID != 0 {
			taskIDs = append(taskIDs, t.TaskID)
		}
	}
	if t, ok := resolve.LookupTask(aliases, task); ok {
		taskIDs, task = append(taskIDs, t.TaskID), ""
	}
	if projectID == 0 && len(taskIDs) == 0 {
		return entries, project, task
	}
	kept := slices.DeleteFunc(slices.Clone(entries), func(e odoo.TimesheetEntry) bool {
		return projectID != 0 && e.ProjectID != projectID ||
			slices.ContainsFunc(taskIDs, func(id int64) bool { return e.TaskID != id })
	})
	return kept, project, task
}
