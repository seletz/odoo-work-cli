package entries

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/booking"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/tui"
)

// batchOps are the flags of entries add that book a batch.
type batchOps struct {
	file         string
	inline       string
	allOrNothing bool
}

// active reports whether a batch was given (--file or --entries).
func (b batchOps) active() bool { return b.file != "" || b.inline != "" }

// readBatch reads the lines of --file (- is stdin) or --entries.
//
// :param stdin: standard input, for --file -
// :returns: the parsed lines, or a validation error
func (b batchOps) read(stdin io.Reader) ([]booking.Line, error) {
	switch {
	case b.inline != "":
		return booking.Parse(strings.NewReader(b.inline))
	case b.file == "-":
		return booking.Parse(stdin)
	}
	f, err := os.Open(b.file)
	if err != nil {
		return nil, apperr.Wrap(apperr.KindValidation, err)
	}
	defer func() { _ = f.Close() }()
	return booking.Parse(f)
}

// proposal is one resolved line of a batch.
type proposal struct {
	line   int
	params odoo.TimesheetWriteParams
	entry  odoo.TimesheetEntry
	dups   []odoo.TimesheetEntry
}

// resolveBatch resolves project and task of every line and finds its
// duplicates. A line whose project or task does not exist is collected;
// every other error (network, auth) ends the run at once.
func resolveBatch(client odoo.Client, lines []booking.Line, params []odoo.TimesheetWriteParams) ([]proposal, error) {
	props := make([]proposal, 0, len(lines))
	var errs []booking.LineError
	for i, l := range lines {
		p := params[i]
		e, err := resolveProposal(client, odoo.TimesheetEntry{
			Date: p.Date, ProjectID: p.ProjectID, TaskID: p.TaskID, Name: p.Name, Hours: p.Hours,
		})
		if err != nil {
			if apperr.KindOf(err) != apperr.KindValidation {
				return nil, err
			}
			errs = append(errs, booking.LineError{Line: l.N, Err: err})
			continue
		}
		// A task-only line books on the task's project.
		p.ProjectID = e.ProjectID
		dups, err := findDuplicates(client, e)
		if err != nil {
			return nil, err
		}
		props = append(props, proposal{line: l.N, params: p, entry: e, dups: dups})
	}
	if len(errs) > 0 {
		return nil, booking.LinesError(len(lines), errs)
	}
	return props, nil
}

// runBatch books the lines of --file or --entries: every line is
// validated and resolved before the first write.
func runBatch(w io.Writer, stdin io.Reader, format output.Format, getClient func() (odoo.Client, error), b batchOps, dryRun bool) error {
	lines, err := b.read(stdin)
	if err != nil {
		return err
	}
	return bookLines(w, format, getClient, lines, dryRun, b.allOrNothing, writeEntryList)
}

// resultWriter prints the machine output of a booked batch: items are the
// created entries (output.Entry) or the proposals (output.EntryDryRun).
type resultWriter func(w io.Writer, format output.Format, items []any) error

// writeEntryList prints the items as a list, the result of entries add.
func writeEntryList(w io.Writer, format output.Format, items []any) error {
	return output.WriteList(w, format, items)
}

// bookLines books the lines of a batch, wherever they come from: every
// line is validated and resolved before the first write. With dryRun the
// proposals are printed instead.
func bookLines(w io.Writer, format output.Format, getClient func() (odoo.Client, error), lines []booking.Line, dryRun, allOrNothing bool, write resultWriter) error {
	params, err := booking.Validate(lines)
	if err != nil {
		return err
	}
	client, err := getClient()
	if err != nil {
		return err
	}
	props, err := resolveBatch(client, lines, params)
	if err != nil {
		return err
	}
	if dryRun {
		return writeBatchDryRun(w, format, props, write)
	}

	ids := make([]int64, 0, len(props))
	for i, p := range props {
		id, err := client.CreateTimesheet(p.params)
		if err != nil {
			return batchWriteError(client, props, ids, i, err, allOrNothing)
		}
		ids = append(ids, id)
	}

	if format.IsMachine() {
		created := make([]any, 0, len(ids))
		for i, id := range ids {
			e, err := client.GetTimesheet(id)
			if err != nil {
				return fmt.Errorf("all %d entries were created, but reading entry %d (line %d) back failed: %w", len(ids), id, props[i].line, err)
			}
			created = append(created, output.NewEntry(*e))
		}
		return write(w, format, created)
	}
	var total float64
	for i, id := range ids {
		_, _ = fmt.Fprintf(w, "Created entry %d (line %d)\n", id, props[i].line)
		total += props[i].params.Hours
	}
	_, _ = fmt.Fprintf(w, "Created %s (%s)\n", plural(len(ids), "entry", "entries"), tui.FormatHours(total))
	return nil
}

// batchWriteError reports the write of props[failed] that failed with err.
// ids are the entries created before it, in line order. With allOrNothing
// they are deleted again. The error has the kind of err, and a detail per
// created line and for the failed one.
func batchWriteError(client odoo.Client, props []proposal, ids []int64, failed int, err error, allOrNothing bool) error {
	var details []apperr.Detail
	var kept, deleted []string
	for i, id := range ids {
		d := apperr.Detail{Line: props[i].line, EntryID: id, Message: "created"}
		ref := fmt.Sprintf("%d (line %d)", id, props[i].line)
		if allOrNothing {
			if derr := client.DeleteTimesheet(id); derr != nil {
				d.Kind = apperr.KindOf(derr)
				d.Message = "created; deleting it again failed: " + derr.Error()
				kept = append(kept, ref)
			} else {
				d.Message = "created and deleted again"
				deleted = append(deleted, ref)
			}
		} else {
			kept = append(kept, ref)
		}
		details = append(details, d)
	}
	line := props[failed].line
	details = append(details, apperr.Detail{Line: line, Kind: apperr.KindOf(err), Message: err.Error()})

	msg := fmt.Sprintf("line %d: %s", line, err)
	if len(deleted) > 0 {
		msg += fmt.Sprintf("; %s %s deleted again (--all-or-nothing)", entryRefs(deleted), wasWere(len(deleted)))
	}
	if len(kept) > 0 {
		if allOrNothing {
			msg += fmt.Sprintf("; deleting %s again failed, so it is kept", entryRefs(kept))
		} else {
			isAre := "is"
			if len(kept) > 1 {
				isAre = "are"
			}
			msg += fmt.Sprintf("; %s %s created and %s kept", entryRefs(kept), wasWere(len(kept)), isAre)
		}
		if last := props[len(props)-1].line; line == last {
			msg += fmt.Sprintf("; line %d was not written", line)
		} else {
			msg += fmt.Sprintf("; lines %d to %d were not written", line, last)
		}
	} else {
		msg += "; nothing was written"
	}
	return apperr.WithDetails(apperr.New(apperr.KindOf(err), "%s", msg), details)
}

func entryRefs(refs []string) string {
	if len(refs) == 1 {
		return "entry " + refs[0]
	}
	return "entries " + strings.Join(refs, ", ")
}

func wasWere(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// writeBatchDryRun prints the proposals: a list of entry_dry_run objects
// in line order, or one block per line.
func writeBatchDryRun(w io.Writer, format output.Format, props []proposal, write resultWriter) error {
	if format.IsMachine() {
		out := make([]any, 0, len(props))
		for _, p := range props {
			out = append(out, output.NewEntryDryRun(p.entry, p.dups))
		}
		return write(w, format, out)
	}
	var total float64
	for _, p := range props {
		total += p.entry.Hours
	}
	_, _ = fmt.Fprintf(w, "Dry run: would create %s (%s); nothing was written.\n",
		plural(len(props), "entry", "entries"), tui.FormatHours(total))
	for _, p := range props {
		e := p.entry
		target := fmt.Sprintf("%s (%d)", e.Project, e.ProjectID)
		if e.TaskID > 0 {
			target += fmt.Sprintf(" / %s (%d)", e.Task, e.TaskID)
		}
		_, _ = fmt.Fprintf(w, "Line %d: %s  %s  %s  %s\n", p.line, e.Date, tui.FormatHours(e.Hours), target, e.Name)
		for _, d := range p.dups {
			_, _ = fmt.Fprintf(w, "  Warning: possible duplicate of entry %d (same day, project, task and description)\n", d.ID)
		}
	}
	return nil
}
