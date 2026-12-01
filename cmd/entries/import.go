package entries

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/seletz/odoo-work-cli/internal/app"
	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/booking"
	"github.com/seletz/odoo-work-cli/internal/config"
	"github.com/seletz/odoo-work-cli/internal/manual"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/tui"
	"github.com/seletz/odoo-work-cli/internal/worktime"
	"github.com/spf13/cobra"
)

type importOps struct {
	worktime     string
	date         string
	dryRun       bool
	emitBatch    bool
	allOrNothing bool
	ifUnbooked   bool
	template     string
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
configuration for that category gives the project and optionally the task (by ID, or by name or alias, resolved like the lines
of entries add --file; --emit-batch keeps the names), the booking text of the
category is the description (but see below), and the rounded time is booked as it is. Categories without time are
left out. A category with time but without a mapping is never guessed: all
unmapped categories are listed in one validation error, and nothing is
written.

The category of a mapping is the exact name or a glob: * stands for any
characters (also none, and also "/"), ? for exactly one. A mapping with the
exact name wins over every glob. A category that several globs match is a
validation error naming them. A mapping with skip = true instead of a
project deliberately does not book its categories: their time is listed as
skipped, in the output and with --json in skipped.

The description of an entry comes from the first of these: the description
template of its mapping, the --description-template flag, and else {text},
the booking text of the category. So the flag is for the mappings without a
description. A template is text with the placeholders {text} (the booking
text), {category}, {projects} (the total-recall projects of the day's
category, comma-separated) and {refs} (its references), e.g.
"{category}: {text}", or a fixed text. Text in square brackets is an
optional section: it is dropped when a placeholder inside it is empty, as in
"{category}[: {refs}]" or "{projects}[ ({refs})]". [[ and ]] are literal
brackets. An unknown placeholder, a single brace, a section without a
placeholder and unbalanced or nested brackets are errors. Space around the
result is removed, and a description longer than 500 characters is cut, with
a warning.

The entries are then booked like a batch of entries add --file: every line
goes through every check before the first write and all invalid lines are
reported together, --dry-run prints the proposals with their possible
duplicates (in Odoo and among the lines) and a summary per day, and with
--all-or-nothing a failed write deletes the entries of the run again.
Importing a day twice books it twice, and other descriptions give no
duplicates: look at the warnings about days that are already booked, or use
--if-unbooked, as for entries add --file.

The estimate is a lower bound: meetings and work without an agent are not
in it. --emit-batch prints the batch as JSON Lines instead of booking it,
without a connection to Odoo; edit it, add the missing lines and book it
with entries add --file.

total-recall lists projects without a category rule of its own as
"uncategorized": each is its own category, named like the project. Such
time is mapped and booked like any other, and every import warns about it,
before anything is written, with the day, hours and booking text and the
line that books it; time that no line books is marked NOT booked. It is a
warning, not an error.

The mapping, the input and the flags are checked before any connection is
made. The mapping is read from the configuration files; with --backend fake
only from the file named with --config, like [aliases].`,
		Example: `  # Preview today's time; nothing is written
  total-recall stats --worktime --range today --json > worktime.json
  odoo-work-cli entries import --worktime worktime.json --dry-run

  # Book one day of a report read from standard input
  total-recall stats --worktime --range this-week --json | odoo-work-cli entries import --worktime - --date 2026-04-09

  # Print the batch, add the meetings, then book everything
  odoo-work-cli entries import --worktime worktime.json --emit-batch > day.jsonl
  odoo-work-cli entries add --file day.jsonl`,
		Annotations: map[string]string{
			manual.Secrets:        "api",
			manual.StaticExamples: "true",
			manual.Output: `As entries add --file: "Created entry ID (line N)" per line and the
total; with --dry-run a "Dry run: would create N entries" line, one line
per entry with its duplicates, and the "Per day" table. First of all, one "Warning:
uncategorized in total-recall" line per uncategorized time.

With --json one object (entry_import.schema.json): dry_run; entries, the
created entries, or with --dry-run the proposals with their line; days, the
summary per day of a dry run ([] after a write); and uncategorized, [] or
one object per uncategorized time with day, project, category, hours, text
and line (null: not booked); and warnings, [] or one object per warning
(kind, date, line, message), also after a write; and skipped, [] or one
object (day, category, hours) per category and day that is not booked
because of skip = true. A cut description is a warning of the kind
description_truncated, with its line. In the table output a "Skipped (skip = true):" line
each, before the entries.

With --emit-batch one JSON object per entry (JSON Lines), the input of
entries add --file, and the warnings and skipped time on standard error; it
cannot be
combined with --json or --format. The line numbers in output and errors
are the lines of this batch.`,
			manual.Schemas: "entry_import",
			manual.Env:     strings.Join(append(manual.OdooEnv(), manual.FakeFailCreateEnv), ", "),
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
			res, err := importReport(cmd.InOrStdin(), deps, ops)
			if err != nil {
				return err
			}
			if ops.emitBatch {
				if _, err := booking.Validate(res.Lines); err != nil {
					return err
				}
				// Standard output is the batch and nothing else.
				reportImport(cmd.ErrOrStderr(), res)
				return writeBatch(cmd.OutOrStdout(), res.Lines)
			}
			if !format.IsMachine() {
				// Before anything else, so it is seen before the write.
				reportImport(cmd.OutOrStdout(), res)
			}
			in := booking.Batch{Lines: res.Lines, Total: len(res.Lines)}
			opts := bookOpts{dryRun: ops.dryRun, allOrNothing: ops.allOrNothing, ifUnbooked: ops.ifUnbooked,
				warnings: truncationWarnings(res.Truncated)}
			return bookLines(cmd.OutOrStdout(), format, depsSource(deps), in, opts, importResultWriter(res))
		},
	}

	cmd.Flags().StringVar(&ops.worktime, "worktime", "", "the worktime JSON of total-recall, read from `FILE` (- is stdin)")
	cmd.Flags().StringVar(&ops.date, "date", "", "import only this day of the report, `YYYY-MM-DD`")
	manual.SetFlagDefault(cmd.Flags(), "date", "every day of the report")
	cmd.Flags().BoolVar(&ops.dryRun, "dry-run", false, dryRunFlagUsage)
	cmd.Flags().BoolVar(&ops.emitBatch, "emit-batch", false, "print the batch as JSON Lines for entries add --file; nothing is booked and Odoo is not asked")
	cmd.Flags().BoolVar(&ops.allOrNothing, "all-or-nothing", false, "when a write fails, delete the entries this run created")
	cmd.Flags().BoolVar(&ops.ifUnbooked, "if-unbooked", false, ifUnbookedFlagUsage)
	cmd.Flags().StringVar(&ops.template, "description-template", "", "the description of entries whose [[mapping]] has none: a `TEMPLATE` with {text}, {category}, {projects}, {refs} and [optional sections]")
	manual.SetFlagDefault(cmd.Flags(), "description-template", "{text}")
	if err := cmd.MarkFlagRequired("worktime"); err != nil {
		panic(err)
	}

	return cmd
}

// importResultWriter prints the result of an import: that of the batch,
// with the uncategorized and skipped time of the report.
func importResultWriter(res worktime.Result) resultWriter {
	return func(w io.Writer, format output.Format, r batchResult) error {
		out := output.EntryImport{Entries: []any{}, Days: []output.BatchDay{}, Uncategorized: uncategorizedOutput(res.Uncategorized),
			Skipped:  skippedOutput(res.Skipped),
			Warnings: append([]output.Warning{}, r.warnings...)}
		if r.dryRun != nil {
			out.DryRun, out.Days = true, r.dryRun.Days
			out.Warnings = r.dryRun.Warnings
			for _, e := range r.dryRun.Entries {
				out.Entries = append(out.Entries, e)
			}
		}
		for _, e := range r.created {
			out.Entries = append(out.Entries, e)
		}
		return output.WriteObject(w, format, out)
	}
}

// checkImportFlags checks --description-template and rejects the flags
// --emit-batch has no use for.
func checkImportFlags(cmd *cobra.Command, ops *importOps) error {
	if cmd.Flags().Changed("description-template") {
		if err := config.CheckDescriptionTemplate(ops.template); err != nil {
			return apperr.New(apperr.KindValidation, "--description-template: %v", err)
		}
	}
	if !ops.emitBatch {
		return nil
	}
	for _, f := range []string{"dry-run", "all-or-nothing", "if-unbooked", "json", "format"} {
		if cmd.Flags().Changed(f) {
			return apperr.New(apperr.KindValidation, "--emit-batch cannot be used with --%s", f)
		}
	}
	return nil
}

// importReport reads the worktime and maps it to the lines of a batch with
// the [[mapping]] of the config files.
func importReport(stdin io.Reader, deps *app.Deps, ops *importOps) (worktime.Result, error) {
	in := stdin
	if ops.worktime != "-" {
		f, err := os.Open(ops.worktime)
		if err != nil {
			return worktime.Result{}, apperr.Wrap(apperr.KindValidation, err)
		}
		defer func() { _ = f.Close() }()
		in = f
	}
	report, err := worktime.Parse(in)
	if err != nil {
		return worktime.Result{}, err
	}
	if deps.FileConfig == nil {
		return worktime.Result{}, errors.New("no loader for the config files")
	}
	cfg, err := deps.FileConfig()
	if err != nil {
		return worktime.Result{}, err
	}
	return report.Import(cfg.Mapping, worktime.Options{Date: ops.date, Template: ops.template})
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

// truncationWarnings warns about every description that was cut.
func truncationWarnings(cut []worktime.Truncated) []output.Warning {
	warnings := make([]output.Warning, 0, len(cut))
	for _, t := range cut {
		warnings = append(warnings, output.Warning{Kind: output.WarnDescriptionTruncated, Date: t.Day, Line: &t.Line,
			Message: fmt.Sprintf("%s: line %d: the description of %q was cut from %d to %d characters",
				t.Day, t.Line, t.Category, t.Length, worktime.MaxDescription)})
	}
	return warnings
}

// reportImport tells what to look at before booking: the uncategorized time,
// the time that is skipped and the descriptions that are cut.
func reportImport(w io.Writer, res worktime.Result) {
	defer printWarnings(w, truncationWarnings(res.Truncated))
	warnUncategorized(w, res.Uncategorized)
	for _, s := range res.Skipped {
		_, _ = fmt.Fprintf(w, "Skipped (skip = true): %s  %s  %s\n", s.Day, tui.FormatHours(float64(s.Seconds)/3600), s.Category)
	}
}

// skippedOutput is the JSON form of skipped, [] when empty.
func skippedOutput(skipped []worktime.Skipped) []output.Skipped {
	out := make([]output.Skipped, 0, len(skipped))
	for _, s := range skipped {
		out = append(out, output.Skipped{Day: s.Day, Category: s.Category, Hours: float64(s.Seconds) / 3600})
	}
	return out
}

// warnUncategorized prints one warning per uncategorized time.
func warnUncategorized(w io.Writer, loose []worktime.Uncategorized) {
	for _, u := range loose {
		day := u.Day
		if day == "" {
			day = "no day"
		}
		what := u.Project
		if u.Text != "" {
			what += fmt.Sprintf("  \"%s\"", u.Text)
		}
		fate := "NOT booked"
		if u.Line > 0 {
			fate = fmt.Sprintf("booked by line %d", u.Line)
		}
		_, _ = fmt.Fprintf(w, "Warning: uncategorized in total-recall (no [worktime] rule): %s  %s  %s (%s)\n",
			day, tui.FormatHours(float64(u.Seconds)/3600), what, fate)
	}
}

// uncategorizedOutput is the JSON form of loose, [] when empty.
func uncategorizedOutput(loose []worktime.Uncategorized) []output.Uncategorized {
	out := make([]output.Uncategorized, 0, len(loose))
	for _, u := range loose {
		o := output.Uncategorized{Project: u.Project, Hours: float64(u.Seconds) / 3600, Text: u.Text}
		if u.Day != "" {
			o.Day = &u.Day
		}
		if u.Category != "" {
			o.Category = &u.Category
		}
		if u.Line > 0 {
			o.Line = &u.Line
		}
		out = append(out, o)
	}
	return out
}
