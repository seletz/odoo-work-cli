package tasks

import (
	"fmt"

	"github.com/seletz/odoo-work-cli/internal/app"
	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/manual"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/resolve"
	"github.com/spf13/cobra"
)

func CMD(deps *app.Deps) *cobra.Command {
	var search, project string
	cmd := &cobra.Command{
		Use:   "tasks [PROJECT]",
		Short: "List Odoo tasks",
		Long: `List the Odoo tasks visible to you: those of the project PROJECT, or
of all projects without it. PROJECT can also be given as --project. The [models.task] filters of the
configuration restrict the list.

PROJECT is a NAME or an ID, resolved as for entries add: a number is an
ID, else an [aliases] name of the configuration, else the one project
whose name is or contains the text, ignoring case (not_found or ambiguous
otherwise).

--search TEXT keeps the tasks whose name contains TEXT, ignoring case. The
ID column is what entries add --task takes.`,
		Example: `  # The tasks of project 1
  odoo-work-cli tasks 1

  # The tasks of the one project named like "beta"
  odoo-work-cli tasks --project beta

  # Tasks named like "review" in any project, as JSON
  odoo-work-cli tasks --search review --json`,
		Annotations: map[string]string{
			manual.Secrets: "api",
			manual.Group:   manual.GroupProjects,
			manual.Output: `The table has the columns ID, Name, Project and Stage. With --search and
no match the command prints "No tasks match TEXT" and exits with 0.

With --json the output is an array of tasks, [] if there are none.`,
			manual.Schemas: "task",
			manual.Errors:  "not_found, ambiguous",
			manual.SeeAlso: "odoo-work-cli projects, how-to/40-find-projects-and-tasks.md",
		},
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := output.FormatOf(cmd)
			if err != nil {
				return err
			}

			ref, given := project, cmd.Flags().Changed("project")
			if len(args) == 1 {
				if given {
					return apperr.New(apperr.KindValidation, "give the project either as argument or with --project, not both")
				}
				ref, given = args[0], true
			}
			if given {
				if err := resolve.CheckRef("project", ref); err != nil {
					return err
				}
			}
			client, err := deps.RequireClient()
			if err != nil {
				return err
			}
			var projectID int64
			if given {
				cfg, err := deps.RequireConfig()
				if err != nil {
					return err
				}
				target, err := resolve.New(client, cfg.Aliases).Resolve(resolve.Query{Project: ref, NoTask: true})
				if err != nil {
					return err
				}
				projectID = target.ProjectID
			}

			var tasks []odoo.TaskInfo
			if search != "" {
				tasks, err = client.SearchTasks(projectID, search)
			} else {
				tasks, err = client.ListTasks(projectID)
			}
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if format.IsMachine() {
				return output.WriteList(w, format, output.NewTasks(tasks))
			}
			if len(tasks) == 0 && search != "" {
				_, _ = fmt.Fprintf(w, "No tasks match %q\n", search)
				return nil
			}
			_, _ = fmt.Fprintf(w, "%-8s %-40s %-30s %s\n", "ID", "Name", "Project", "Stage")
			_, _ = fmt.Fprintf(w, "%-8s %-40s %-30s %s\n", "--------", "----------------------------------------", "------------------------------", "--------------------")
			for _, t := range tasks {
				_, _ = fmt.Fprintf(w, "%-8d %-40s %-30s %s\n", t.ID, t.Name, t.Project, t.Stage)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "only tasks of this project, `NAME|ID`; the same as the PROJECT argument")
	cmd.Flags().StringVar(&search, "search", "", "only tasks whose name contains `TEXT` (case-insensitive)")
	output.AddFlags(cmd.Flags())
	return cmd
}
