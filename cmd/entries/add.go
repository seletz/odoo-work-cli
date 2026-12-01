package entries

import (
	"fmt"
	"strings"

	"github.com/seletz/odoo-work-cli/internal/app"
	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/manual"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/spf13/cobra"
)

func addCmd(deps *app.Deps) *cobra.Command {
	ops := &subOps{}
	batch := &batchOps{}
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "add",
		Short: "Create a new timesheet entry",
		Long: `Create a timesheet entry of --hours on the day --date (default today)
with the description --description, on a project and, optionally, one of
its tasks. Name them with --project and --task, or give IDs with
--project-id and --task-id.

--project and --task take a NAME or an ID. A number is an ID. Otherwise an
[aliases] name of the configuration applies ("PROJECT" or "PROJECT/TASK"),
and else the text is matched against the names, ignoring case: the one
named exactly so, else the one whose name contains it. Tasks are matched
within the project. No match fails with not_found; several fail with
ambiguous and are listed as candidates, with their company. Nothing is
written then.

An alias wins over a project or task named exactly like it. An alias whose
project or task does not exist fails with not_found, naming the alias.

With --json the written (or proposed) entry has resolved_by, which says how
the project and the task you referred to became IDs: id, alias, exact or
substring (null for one you did not refer to). The --dry-run table notes it
for names and aliases.

--hours takes decimal hours (2.5) or H:MM (2:30) and must be greater than
zero. The input is checked before any connection is made.

With --dry-run the input is validated, project and task are resolved
(an unknown project, or a task of another project, is a validation
error), and the entry that would be created is printed; nothing is
written. Entries of the same day with the same project, task and
description are reported as possible duplicates.

--file books several entries in one run, e.g. a whole day: FILE holds one
JSON object per line (JSON Lines) or a JSON array of them; --file - reads
standard input, --entries takes the same text inline. Each object has
date (YYYY-MM-DD, default today), project_id or project, task_id or task
(optional), hours (a number or "H:MM") and description; any other field
is an error. project and task take a name, an alias or an ID, like
--project and --task, and are resolved once for the whole batch. Every
line goes through every check before the first write: that it parses, its
values, and that its project and task exist and are unique. All invalid
lines are reported together by line number (a name that matches nothing
is not_found, one that matches several ambiguous, in the line's details),
and nothing is written. With --dry-run
the proposal of every line is printed with its possible duplicates, in
Odoo and among the other lines of the batch, followed by a summary per
day: the hours of the batch, the hours already booked, the attended hours
and what stays unbooked after the batch. A batch replaces --project-id,
--task-id, --date, --hours and --description.

A batch warns about every day that already has entries ("already booked
10:30, this adds 9:30"), in a dry run and before a write. With
--if-unbooked the batch is all or nothing: if any of its days has entries,
nothing is written, not even the lines of the free days, and the command
fails with a validation error naming those days with their booked hours
(details: one per day, with date and the first of its lines). With
--dry-run it fails the same way. Invalid lines are reported first.

If a write fails midway, the entries already created are kept and named
in the error; with --all-or-nothing they are deleted again.`,
		Example: `  # Preview 90 minutes on a task without writing anything
  odoo-work-cli entries add --project-id 1 --task-id 13 --date 2026-04-09 --hours 1:30 --description "Review fuzzy matching" --dry-run

  # The same with names instead of IDs
  odoo-work-cli entries add --project alpha --task implementation --date 2026-04-09 --hours 1:30 --description "Review fuzzy matching" --dry-run

  # Book 45 minutes
  odoo-work-cli entries add --project-id 2 --task-id 22 --date 2026-04-09 --hours 0:45 --description "Answer support mail"

  # Book and print the created entry as JSON
  odoo-work-cli entries add --project-id 3 --task-id 31 --date 2026-04-09 --hours 0.5 --description "Standup" --json

  # Preview two entries of one day, given inline (--file day.jsonl reads them from a file)
  odoo-work-cli entries add --dry-run --entries '[{"date":"2026-04-10","project_id":1,"task_id":13,"hours":"2:00","description":"Review"},{"date":"2026-04-10","project":"beta","task":"support","hours":0.75,"description":"Support"}]'`,
		Annotations: map[string]string{
			manual.Secrets: "api",
			manual.Errors:  "not_found, ambiguous",
			manual.Output: `Prints "Created entry ID". With --dry-run, "Dry run: would create this
entry; nothing was written." followed by the entry, and a warning per
possible duplicate.

With --json the created entry. With --dry-run and --json the proposed
entry with id null, dry_run true and duplicates (entry_dry_run.schema.json).

With --file or --entries: a "Warning:" line per day already booked, then
"Created entry ID (line N)" per line and the total; with --dry-run a "Dry run: would create N entries" line, one line
per entry with its duplicates, and a "Per day" table (batch, already
booked, attended, unbooked after it). With --json the created entries, one
per input line in input order; with --dry-run one object with dry_run,
entries (the proposals with their line, duplicates are entries or
{"line": N}), days (with already_booked) and warnings
(entry_batch_dry_run.schema.json); a write prints its warnings on
standard error. Invalid lines
give one validation error whose details name each line; a failed write
gives the error of that write, with details for the lines already created
(entry_id).`,
			manual.Schemas: "entry, entry_dry_run, entry_batch_dry_run",
			manual.Env:     strings.Join(append(manual.OdooEnv(), manual.FakeFailCreateEnv), ", "),
			manual.SeeAlso: "odoo-work-cli projects, odoo-work-cli tasks, how-to/20-book-time.md, how-to/25-book-a-day.md, how-to/50-dry-run.md",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := output.FormatOf(cmd)
			if err != nil {
				return err
			}
			if err := checkAddFlags(cmd, *batch); err != nil {
				return err
			}
			if batch.active() {
				return runBatch(cmd.OutOrStdout(), cmd.ErrOrStderr(), cmd.InOrStdin(), format, depsSource(deps), *batch, dryRun)
			}
			if err := checkRefs(cmd, ops); err != nil {
				return err
			}
			refs := ops.project != "" || ops.task != ""
			projectID := ops.projectID
			if refs {
				// A placeholder, so the other input is checked before the
				// connection that resolves the references.
				projectID = max(projectID, 1)
			}
			params, err := buildTimesheetWriteParams(projectID,
				ops.taskID,
				ops.date,
				ops.description,
				ops.hours)
			if err != nil {
				return err
			}
			client, err := deps.RequireClient()
			if err != nil {
				return err
			}

			by := idFlags(cmd, ops)
			if refs {
				target, err := resolveRefs(cmd, deps, client, ops, 0)
				if err != nil {
					return err
				}
				params.ProjectID, params.TaskID = target.ProjectID, target.TaskID
				by = target.By
			}

			if dryRun {
				return writeDryRun(cmd.OutOrStdout(), format, client, "create", odoo.TimesheetEntry{
					Date: params.Date, ProjectID: params.ProjectID, TaskID: params.TaskID,
					Name: params.Name, Hours: params.Hours,
				}, by)
			}

			id, err := client.CreateTimesheet(params)
			if err != nil {
				return err
			}

			w := cmd.OutOrStdout()
			if format.IsMachine() {
				entry, err := client.GetTimesheet(id)
				if err != nil {
					return fmt.Errorf("entry %d was created, but reading it back failed: %w", id, err)
				}
				result := output.NewEntry(*entry)
				result.ResolvedBy = resolvedBy(by)
				return output.WriteObject(w, format, result)
			}
			_, _ = fmt.Fprintf(w, "Created entry %d\n", id)
			return nil
		},
	}

	cmd.Flags().Int64Var(&ops.projectID, "project-id", 0, "`ID` of the project to book on (see projects); required unless --task-id, --file or --entries")
	cmd.Flags().Int64Var(&ops.taskID, "task-id", 0, "`ID` of the task to book on (see tasks); must belong to the project")
	addRefFlags(cmd, ops)
	cmd.Flags().StringVar(&ops.date, "date", "", "day of the entry, `YYYY-MM-DD`")
	cmd.Flags().StringVar(&ops.hours, "hours", "", "hours worked, decimal (2.5) or `H`:MM (2:30); required unless --file or --entries")
	cmd.Flags().StringVar(&ops.description, "description", "", "`TEXT` describing the work; required unless --file or --entries")
	manual.SetFlagDefault(cmd.Flags(), "date", "today")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, dryRunFlagUsage)
	cmd.Flags().StringVar(&batch.file, "file", "", "book every entry of `FILE` (JSON Lines or a JSON array; - is stdin) instead of one")
	cmd.Flags().StringVar(&batch.inline, "entries", "", "book the entries of `JSON` (an array or JSON Lines) instead of one")
	cmd.Flags().BoolVar(&batch.allOrNothing, "all-or-nothing", false, "with --file or --entries: when a write fails, delete the entries this run created")

	cmd.Flags().BoolVar(&batch.ifUnbooked, "if-unbooked", false, "with --file or --entries: "+ifUnbookedFlagUsage)

	return cmd
}

// singleFlags are the flags of one entry; a batch replaces them.
var singleFlags = []string{"project-id", "task-id", "project", "task", "date", "hours", "description"}

// checkAddFlags checks the combination of single-entry and batch flags.
// Without a batch, --hours and --description are required.
func checkAddFlags(cmd *cobra.Command, b batchOps) error {
	changed := func(name string) bool { return cmd.Flags().Changed(name) }
	if changed("file") && changed("entries") {
		return apperr.New(apperr.KindValidation, "--file and --entries cannot be used together")
	}
	if b.active() {
		for _, f := range singleFlags {
			if changed(f) {
				return apperr.New(apperr.KindValidation, "--file and --entries replace --project-id, --task-id, --project, --task, --date, --hours and --description; --%s cannot be used with them", f)
			}
		}
		return nil
	}
	if b.allOrNothing {
		return apperr.New(apperr.KindValidation, "--all-or-nothing needs --file or --entries")
	}
	if b.ifUnbooked {
		return apperr.New(apperr.KindValidation, "--if-unbooked needs --file or --entries")
	}
	var missing []string
	for _, f := range []string{"description", "hours"} {
		if !changed(f) {
			missing = append(missing, `"`+f+`"`)
		}
	}
	if len(missing) > 0 {
		return apperr.New(apperr.KindValidation, "required flag(s) %s not set", strings.Join(missing, ", "))
	}
	return nil
}
