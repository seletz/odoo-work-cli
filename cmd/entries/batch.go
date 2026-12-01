package entries

import (
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/booking"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/parsing"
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

// read reads the lines of --file (- is stdin) or --entries. Lines that do
// not parse are in the Errs of the batch.
//
// :param stdin: standard input, for --file -
// :returns: the batch, or a validation error for unreadable input
func (b batchOps) read(stdin io.Reader) (booking.Batch, error) {
	switch {
	case b.inline != "":
		return booking.Read(strings.NewReader(b.inline))
	case b.file == "-":
		return booking.Read(stdin)
	}
	f, err := os.Open(b.file)
	if err != nil {
		return booking.Batch{}, apperr.Wrap(apperr.KindValidation, err)
	}
	defer func() { _ = f.Close() }()
	return booking.Read(f)
}

// proposal is one resolved line of a batch.
type proposal struct {
	line   int
	params odoo.TimesheetWriteParams
	entry  odoo.TimesheetEntry
	dups   []odoo.TimesheetEntry
	// dupLines are other lines of the batch with the same booking.
	dupLines []int
}

// dayEntries lists the entries of a day at most once per run.
type dayEntries struct {
	client odoo.Client
	days   map[string][]odoo.TimesheetEntry
}

func (d *dayEntries) get(date string) ([]odoo.TimesheetEntry, error) {
	if e, ok := d.days[date]; ok {
		return e, nil
	}
	from, to, err := parsing.ParseDateRange(date)
	if err != nil {
		return nil, apperr.Wrap(apperr.KindValidation, err)
	}
	e, err := d.client.ListAllTimesheets(from, to)
	if err != nil {
		return nil, err
	}
	d.days[date] = e
	return e, nil
}

// resolveBatch resolves project and task of every checked line and finds
// its duplicates in Odoo and in the batch. A line whose project or task
// does not exist is returned in errs; every other error (network, auth)
// is returned as err at once.
func resolveBatch(client odoo.Client, days *dayEntries, checked []booking.Checked) ([]proposal, []booking.LineError, error) {
	var props []proposal
	var errs []booking.LineError
	for _, c := range checked {
		p := c.Params
		e, err := resolveProposal(client, odoo.TimesheetEntry{
			Date: p.Date, ProjectID: p.ProjectID, TaskID: p.TaskID, Name: p.Name, Hours: p.Hours,
		})
		if err != nil {
			if apperr.KindOf(err) != apperr.KindValidation {
				return nil, nil, err
			}
			errs = append(errs, booking.LineError{Line: c.Line.N, Err: err})
			continue
		}
		// A task-only line books on the task's project.
		p.ProjectID = e.ProjectID
		day, err := days.get(e.Date)
		if err != nil {
			return nil, nil, err
		}
		var dups []odoo.TimesheetEntry
		for _, d := range day {
			if sameBooking(d, e) {
				dups = append(dups, d)
			}
		}
		props = append(props, proposal{line: c.Line.N, params: p, entry: e, dups: dups})
	}
	lines := make([]int, len(props))
	params := make([]odoo.TimesheetWriteParams, len(props))
	for i, p := range props {
		lines[i], params[i] = p.line, p.params
	}
	dupLines := booking.DuplicateLines(lines, params)
	for i := range props {
		props[i].dupLines = dupLines[props[i].line]
	}
	return props, errs, nil
}

// sameBooking is the duplicate rule of findDuplicates: same day, project,
// task and description.
func sameBooking(d, e odoo.TimesheetEntry) bool {
	return d.ID != e.ID && d.Date == e.Date && d.ProjectID == e.ProjectID && d.TaskID == e.TaskID &&
		strings.TrimSpace(d.Name) == strings.TrimSpace(e.Name)
}

// notChecked reports the line errors found so far when the connection
// needed for the remaining checks failed; without line errors it is err.
func notChecked(total int, errs []booking.LineError, err error) error {
	if len(errs) == 0 {
		return err
	}
	e := booking.LinesError(total, errs)
	e.Msg += "\n  projects and tasks of the other lines were not checked: " + err.Error()
	return e
}

// runBatch books the lines of --file or --entries. Every line goes through
// every check (parse, values, project and task) before the first write, so
// all problems are reported in one round.
func runBatch(w io.Writer, stdin io.Reader, format output.Format, getClient func() (odoo.Client, error), b batchOps, dryRun bool) error {
	in, err := b.read(stdin)
	if err != nil {
		return err
	}
	return bookLines(w, format, getClient, in, dryRun, b.allOrNothing, writeBatchResult)
}

// batchResult is the machine output of a booked batch: the proposals of a
// dry run, or the created entries.
type batchResult struct {
	dryRun  *output.BatchDryRun
	created []output.Entry
}

// resultWriter prints a batchResult in the shape of its command.
type resultWriter func(w io.Writer, format output.Format, r batchResult) error

// writeBatchResult prints the result of entries add: the dry-run object, or
// the list of created entries.
func writeBatchResult(w io.Writer, format output.Format, r batchResult) error {
	if r.dryRun != nil {
		return output.WriteObject(w, format, *r.dryRun)
	}
	return output.WriteList(w, format, r.created)
}

// bookLines books the lines of a batch, wherever they come from: every line
// goes through every check before the first write. With dryRun the
// proposals are printed instead.
func bookLines(w io.Writer, format output.Format, getClient func() (odoo.Client, error), in booking.Batch, dryRun, allOrNothing bool, write resultWriter) error {
	checked, localErrs := booking.Check(in.Lines)
	errs := append(slices.Clone(in.Errs), localErrs...)
	if len(checked) == 0 {
		return booking.LinesError(in.Total, errs)
	}
	client, err := getClient()
	if err != nil {
		return notChecked(in.Total, errs, err)
	}
	days := &dayEntries{client: client, days: map[string][]odoo.TimesheetEntry{}}
	props, remoteErrs, err := resolveBatch(client, days, checked)
	if err != nil {
		return notChecked(in.Total, errs, err)
	}
	if errs = append(errs, remoteErrs...); len(errs) > 0 {
		return booking.LinesError(in.Total, errs)
	}
	if dryRun {
		summary, err := summarizeDays(client, days, props, time.Now())
		if err != nil {
			return err
		}
		return writeBatchDryRun(w, format, props, summary, write)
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
		created := make([]output.Entry, 0, len(ids))
		for i, id := range ids {
			e, err := client.GetTimesheet(id)
			if err != nil {
				return fmt.Errorf("all %d entries were created, but reading entry %d (line %d) back failed: %w", len(ids), id, props[i].line, err)
			}
			created = append(created, output.NewEntry(*e))
		}
		return write(w, format, batchResult{created: created})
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

// summarizeDays sums the batch per day, oldest first, with the hours
// already booked and the attended hours of that day.
func summarizeDays(client odoo.Client, days *dayEntries, props []proposal, now time.Time) ([]output.BatchDay, error) {
	batch := map[string]float64{}
	var dates []string
	for _, p := range props {
		if _, ok := batch[p.entry.Date]; !ok {
			dates = append(dates, p.entry.Date)
		}
		batch[p.entry.Date] += p.entry.Hours
	}
	slices.Sort(dates)
	out := make([]output.BatchDay, 0, len(dates))
	for _, date := range dates {
		entries, err := days.get(date)
		if err != nil {
			return nil, err
		}
		var booked float64
		for _, e := range entries {
			if e.Date == date {
				booked += e.Hours
			}
		}
		from, err := time.ParseInLocation("2006-01-02", date, time.Local)
		if err != nil {
			return nil, apperr.Wrap(apperr.KindValidation, err)
		}
		to := from.AddDate(0, 0, 1)
		recs, err := client.ListAttendance(from, to)
		if err != nil {
			return nil, err
		}
		// A record belongs to the day of its check-in.
		recs = slices.DeleteFunc(recs, func(r odoo.AttendanceRecord) bool {
			return r.CheckIn.Before(from) || !r.CheckIn.Before(to)
		})
		out = append(out, output.NewBatchDay(date, batch[date], booked, odoo.SumAttendanceHours(recs, now)))
	}
	return out, nil
}

// signedHours formats hours as [-]H:MM, also for zero.
func signedHours(h float64) string {
	m := int64(math.Round(h * 60))
	sign := ""
	if m < 0 {
		sign, m = "-", -m
	}
	return fmt.Sprintf("%s%d:%02d", sign, m/60, m%60)
}

// writeBatchDryRun prints the proposals and the summary per day: one
// entry_batch_dry_run object, or one line per entry and per day.
func writeBatchDryRun(w io.Writer, format output.Format, props []proposal, days []output.BatchDay, write resultWriter) error {
	if format.IsMachine() {
		out := output.BatchDryRun{DryRun: true, Entries: make([]output.BatchProposal, 0, len(props)), Days: days}
		for _, p := range props {
			out.Entries = append(out.Entries, output.NewBatchProposal(p.line, p.entry, p.dups, p.dupLines))
		}
		return write(w, format, batchResult{dryRun: &out})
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
		for _, l := range p.dupLines {
			_, _ = fmt.Fprintf(w, "  Warning: possible duplicate of line %d (same day, project, task and description)\n", l)
		}
	}
	_, _ = fmt.Fprintln(w, "Per day (this batch, already booked, attended, unbooked after it):")
	for _, d := range days {
		_, _ = fmt.Fprintf(w, "  %s  %s  %s  %s  %s\n", d.Date, signedHours(d.Hours), signedHours(d.BookedHours),
			signedHours(d.AttendedHours), signedHours(d.UnbookedHours))
	}
	return nil
}
