package entries

import (
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/seletz/odoo-work-cli/internal/app"
	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/booking"
	"github.com/seletz/odoo-work-cli/internal/manual"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/worktime"
	"github.com/spf13/cobra"
)

type importOps struct {
	worktime     string
	date         string
	dryRun       bool
	emitBatch    bool
	allOrNothing bool
}

func importCmd(deps *app.Deps) *cobra.Command {
	ops := &importOps{}
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Book the working time estimated by total-recall",
		Long: `Book the working time of a day, or of several, from the JSON of
"total-recall stats --worktime --json". --worktime FILE reads it from a
file, --worktime - from standard input. --date takes one day out of a
report that covers several.

Every category of a day becomes one entry: the [[mapping]] table of the
configuration with exactly that category name gives the project and
optionally the task, the booking text of the category is the description,
and the rounded time is booked as it is. Categories without time are
skipped. A category with time but without a mapping is never guessed: all
unmapped categories are listed in one validation error, and nothing is
written.

The entries are then booked like a batch of entries add --file: every line
is checked and its project and task resolved before the first write,
--dry-run prints the proposals with their possible duplicates, and with
--all-or-nothing a failed write deletes the entries of the run again.
Importing a day twice books it twice; look at the duplicates of a dry run.

The estimate is a lower bound: meetings and work without an agent are not
in it. --emit-batch prints the batch as JSON Lines instead of booking it,
without a connection to Odoo; edit it, add the missing lines and book it
with entries add --file.

The mapping, the input and the flags are checked before any connection is
made. The mapping is read from the configuration files, with --backend fake
too.`,
		Example: `  # Preview today's time; nothing is written
  total-recall stats --worktime --range today --json > worktime.json
  odoo-work-cli entries import --worktime worktime.json --dry-run

  # Book one day of a report read from standard input
  total-recall stats --worktime --range this-week --json | odoo-work-cli entries import --worktime - --date 2026-04-09

  # Print the batch, add the meetings, then book everything
  odoo-work-cli entries import --worktime worktime.json --emit-batch > day.jsonl
  odoo-work-cli entries add --file day.jsonl`,
		Annotations: map[string]string{
			manual.StaticExamples: "true",
			manual.Output: `As entries add --file: "Created entry ID (line N)" per line and the
total; with --dry-run a "Dry run: would create N entries" line, then one
line per entry with its duplicates. With --json a list: the created
entries, or with --dry-run the proposals (entry_dry_run.schema.json).

With --emit-batch one JSON object per entry (JSON Lines), the input of
entries add --file; it cannot be combined with --json or --format. The line
numbers in output and errors are the lines of this batch.`,
			manual.Schemas: "entry, entry_dry_run",
			manual.Files:   manual.FileGlobalConfig + ", " + manual.FileLocalConfig,
			manual.SeeAlso: "odoo-work-cli entries add, how-to/25-book-a-day.md, reference/40-configuration.md",
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := output.FormatOf(cmd)
			if err != nil {
				return err
			}
			if err := checkImportFlags(cmd, ops); err != nil {
				return err
			}
			lines, err := importLines(cmd.InOrStdin(), deps, ops)
			if err != nil {
				return err
			}
			if ops.emitBatch {
				if _, err := booking.Validate(lines); err != nil {
					return err
				}
				return writeBatch(cmd.OutOrStdout(), lines)
			}
			return bookLines(cmd.OutOrStdout(), format, deps.RequireClient, lines, ops.dryRun, ops.allOrNothing)
		},
	}

	cmd.Flags().StringVar(&ops.worktime, "worktime", "", "the worktime JSON of total-recall, read from `FILE` (- is stdin)")
	cmd.Flags().StringVar(&ops.date, "date", "", "import only this day of the report, `YYYY-MM-DD`")
	manual.SetFlagDefault(cmd.Flags(), "date", "every day of the report")
	cmd.Flags().BoolVar(&ops.dryRun, "dry-run", false, dryRunFlagUsage)
	cmd.Flags().BoolVar(&ops.emitBatch, "emit-batch", false, "print the batch as JSON Lines for entries add --file; nothing is booked and Odoo is not asked")
	cmd.Flags().BoolVar(&ops.allOrNothing, "all-or-nothing", false, "when a write fails, delete the entries this run created")
	if err := cmd.MarkFlagRequired("worktime"); err != nil {
		panic(err)
	}

	return cmd
}

// checkImportFlags rejects the flags --emit-batch has no use for.
func checkImportFlags(cmd *cobra.Command, ops *importOps) error {
	if !ops.emitBatch {
		return nil
	}
	for _, f := range []string{"dry-run", "all-or-nothing", "json", "format"} {
		if cmd.Flags().Changed(f) {
			return apperr.New(apperr.KindValidation, "--emit-batch cannot be used with --%s", f)
		}
	}
	return nil
}

// importLines reads the worktime and maps it to the lines of a batch with
// the [[mapping]] of the config files.
func importLines(stdin io.Reader, deps *app.Deps, ops *importOps) ([]booking.Line, error) {
	in := stdin
	if ops.worktime != "-" {
		f, err := os.Open(ops.worktime)
		if err != nil {
			return nil, apperr.Wrap(apperr.KindValidation, err)
		}
		defer func() { _ = f.Close() }()
		in = f
	}
	report, err := worktime.Parse(in)
	if err != nil {
		return nil, err
	}
	if deps.FileConfig == nil {
		return nil, errors.New("no loader for the config files")
	}
	cfg, err := deps.FileConfig()
	if err != nil {
		return nil, err
	}
	return report.Lines(cfg.Mapping, ops.date)
}

// writeBatch prints lines as JSON Lines, the input of entries add --file.
func writeBatch(w io.Writer, lines []booking.Line) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, l := range lines {
		if err := enc.Encode(l); err != nil {
			return apperr.Wrap(apperr.KindInternal, err)
		}
	}
	return nil
}
