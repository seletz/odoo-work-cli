package entries

import (
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/seletz/odoo-work-cli/internal/app"
	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/booking"
	"github.com/seletz/odoo-work-cli/internal/config"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/parsing"
	"github.com/seletz/odoo-work-cli/internal/resolve"
	"github.com/seletz/odoo-work-cli/internal/tui"
)

// batchOps are the flags of entries add that book a batch.
type batchOps struct {
	file         string
	inline       string
	allOrNothing bool
	ifUnbooked   bool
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
	// by tells how project and task were resolved.
	by resolve.How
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
// its duplicates in Odoo and in the batch. References (project, task) go
// through one resolver for the whole batch, so projects and tasks are
// listed at most once. A line whose project or task cannot be resolved or
// does not exist is returned in errs; every other error (network, auth)
// is returned as err at once.
func resolveBatch(client odoo.Client, aliases func() (config.Aliases, error), days *dayEntries, checked []booking.Checked) ([]proposal, []booking.LineError, error) {
	var props []proposal
	var errs []booking.LineError
	var resolver *resolve.Resolver
	for _, c := range checked {
		p := c.Params
		by := idsOf(c.Line)
		if c.Line.HasRefs() {
			if resolver == nil {
				a, err := aliases()
				if err != nil {
					return nil, nil, err
				}
				resolver = resolve.New(client, a)
			}
			target, err := resolver.Resolve(resolve.Query{
				Project: c.Line.Project, Task: c.Line.Task, ProjectID: c.Line.ProjectID, TaskID: c.Line.TaskID,
			})
			if err != nil {
				if !lineFailure(err) {
					return nil, nil, err
				}
				errs = append(errs, booking.LineError{Line: c.Line.N, Err: err})
				continue
			}
			p.ProjectID, p.TaskID, by = target.ProjectID, target.TaskID, target.By
		}
		e, err := resolveProposal(client, odoo.TimesheetEntry{
			Date: p.Date, ProjectID: p.ProjectID, TaskID: p.TaskID, Name: p.Name, Hours: p.Hours,
		})
		if err != nil {
			if !lineFailure(err) {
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
		props = append(props, proposal{line: c.Line.N, params: p, entry: e, dups: dups, by: by})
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

// lineFailure reports whether err concerns the line itself (its values or
// references), so the other lines can still be checked.
func lineFailure(err error) bool {
	switch apperr.KindOf(err) {
	case apperr.KindValidation, apperr.KindNotFound, apperr.KindAmbiguous:
		return true
	}
	return false
}

// idsOf is resolved_by of a line that gives project and task by ID.
func idsOf(l booking.Line) resolve.How {
	var by resolve.How
	if l.ProjectID != 0 {
		by.Project = resolve.ByID
	}
	if l.TaskID != 0 {
		by.Task = resolve.ByID
	}
	return by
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
func runBatch(w, errW io.Writer, stdin io.Reader, format output.Format, src batchSource, b batchOps, dryRun bool) error {
	in, err := b.read(stdin)
	if err != nil {
		return err
	}
	opts := bookOpts{dryRun: dryRun, allOrNothing: b.allOrNothing, ifUnbooked: b.ifUnbooked}
	return bookLines(w, format, src, in, opts, writeBatchResult(errW))
}

// bookOpts says how bookLines books.
type bookOpts struct {
	dryRun       bool
	allOrNothing bool
	// ifUnbooked refuses the lines of days that already have entries.
	ifUnbooked bool
	// warnings are what the producer of the lines warns about. It prints
	// them itself; they are for the machine output.
	warnings []output.Warning
}

// batchSource gives a batch its connection and, only when a line names a
// project or task, the configured aliases.
type batchSource struct {
	client  func() (odoo.Client, error)
	aliases func() (config.Aliases, error)
}

// depsSource is the batchSource of a command.
func depsSource(deps *app.Deps) batchSource {
	return batchSource{
		client: deps.RequireClient,
		aliases: func() (config.Aliases, error) {
			cfg, err := deps.RequireConfig()
			if err != nil {
				return nil, err
			}
			return cfg.Aliases, nil
		},
	}
}

// batchResult is the machine output of a booked batch: the proposals of a
// dry run, or the created entries.
type batchResult struct {
	dryRun  *output.BatchDryRun
	created []output.Entry
	// warnings are those of a write; a dry run has them in dryRun.
	warnings []output.Warning
}

// resultWriter prints a batchResult in the shape of its command.
type resultWriter func(w io.Writer, format output.Format, r batchResult) error

// writeBatchResult prints the result of entries add: the dry-run object, or
// the list of created entries. That list has no room for the warnings of a
// write, so they go to errW.
func writeBatchResult(errW io.Writer) resultWriter {
	return func(w io.Writer, format output.Format, r batchResult) error {
		if r.dryRun != nil {
			return output.WriteObject(w, format, *r.dryRun)
		}
		printWarnings(errW, r.warnings)
		return output.WriteList(w, format, r.created)
	}
}

// bookLines books the lines of a batch, wherever they come from: every line
// goes through every check before the first write. With dryRun the
// proposals are printed instead.
func bookLines(w io.Writer, format output.Format, src batchSource, in booking.Batch, opts bookOpts, write resultWriter) error {
	checked, localErrs := booking.Check(in.Lines)
	errs := append(slices.Clone(in.Errs), localErrs...)
	if len(checked) == 0 {
		return booking.LinesError(in.Total, errs)
	}
	client, err := src.client()
	if err != nil {
		return notChecked(in.Total, errs, err)
	}
	days := &dayEntries{client: client, days: map[string][]odoo.TimesheetEntry{}}
	props, remoteErrs, err := resolveBatch(client, src.aliases, days, checked)
	if err != nil {
		return notChecked(in.Total, errs, err)
	}
	if errs = append(errs, remoteErrs...); len(errs) > 0 {
		return booking.LinesError(in.Total, errs)
	}
	var refused []refusedDay
	if opts.ifUnbooked {
		if props, refused, err = refuseBookedDays(days, props); err != nil {
			return err
		}
	}
	if opts.dryRun {
		if len(refused) > 0 {
			return refusedError(refused, props, nil, true)
		}
		summary, err := summarizeDays(client, days, props, time.Now())
		if err != nil {
			return err
		}
		return writeBatchDryRun(w, format, props, summary, opts.warnings, write)
	}

	// Before the first write, so it is about the entries that were there.
	totals, err := dayTotals(days, props)
	if err != nil {
		return err
	}
	booked := alreadyBooked(totals)
	if !format.IsMachine() {
		printWarnings(w, booked)
	}
	warnings := append(slices.Clone(opts.warnings), booked...)

	ids := make([]int64, 0, len(props))
	for i, p := range props {
		id, err := client.CreateTimesheet(p.params)
		if err != nil {
			return withRefused(batchWriteError(client, props, ids, i, err, opts.allOrNothing), refused)
		}
		ids = append(ids, id)
	}

	if format.IsMachine() {
		if len(refused) > 0 {
			// The error envelope is the whole output: it names the entries.
			return refusedError(refused, props, ids, false)
		}
		created := make([]output.Entry, 0, len(ids))
		for i, id := range ids {
			e, err := client.GetTimesheet(id)
			if err != nil {
				return fmt.Errorf("all %d entries were created, but reading entry %d (line %d) back failed: %w", len(ids), id, props[i].line, err)
			}
			entry := output.NewEntry(*e)
			entry.ResolvedBy = resolvedBy(props[i].by)
			created = append(created, entry)
		}
		return write(w, format, batchResult{created: created, warnings: warnings})
	}
	var total float64
	for i, id := range ids {
		_, _ = fmt.Fprintf(w, "Created entry %d (line %d)\n", id, props[i].line)
		total += props[i].params.Hours
	}
	if len(ids) > 0 {
		_, _ = fmt.Fprintf(w, "Created %s (%s)\n", plural(len(ids), "entry", "entries"), tui.FormatHours(total))
	}
	if len(refused) > 0 {
		return refusedError(refused, props, ids, false)
	}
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

// dayTotals sums the batch per day, oldest first, with the hours already
// booked that day; the attended hours are left 0.
func dayTotals(days *dayEntries, props []proposal) ([]output.BatchDay, error) {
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
		booked, count, err := days.booked(date)
		if err != nil {
			return nil, err
		}
		d := output.NewBatchDay(date, batch[date], booked, 0)
		d.AlreadyBooked = count > 0
		out = append(out, d)
	}
	return out, nil
}

// summarizeDays is dayTotals with the attended hours of each day.
func summarizeDays(client odoo.Client, days *dayEntries, props []proposal, now time.Time) ([]output.BatchDay, error) {
	totals, err := dayTotals(days, props)
	if err != nil {
		return nil, err
	}
	for i, t := range totals {
		from, err := time.ParseInLocation("2006-01-02", t.Date, time.Local)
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
		d := output.NewBatchDay(t.Date, t.Hours, t.BookedHours, odoo.SumAttendanceHours(recs, now))
		d.AlreadyBooked = t.AlreadyBooked
		totals[i] = d
	}
	return totals, nil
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
func writeBatchDryRun(w io.Writer, format output.Format, props []proposal, days []output.BatchDay, produced []output.Warning, write resultWriter) error {
	booked := alreadyBooked(days)
	if format.IsMachine() {
		out := output.BatchDryRun{DryRun: true, Entries: make([]output.BatchProposal, 0, len(props)), Days: days,
			Warnings: append(append([]output.Warning{}, produced...), booked...)}
		for _, p := range props {
			bp := output.NewBatchProposal(p.line, p.entry, p.dups, p.dupLines)
			bp.ResolvedBy = resolvedBy(p.by)
			out.Entries = append(out.Entries, bp)
		}
		return write(w, format, batchResult{dryRun: &out})
	}
	printWarnings(w, booked)
	var total float64
	for _, p := range props {
		total += p.entry.Hours
	}
	_, _ = fmt.Fprintf(w, "Dry run: would create %s (%s); nothing was written.\n",
		plural(len(props), "entry", "entries"), tui.FormatHours(total))
	for _, p := range props {
		e := p.entry
		target := fmt.Sprintf("%s (%d)%s", e.Project, e.ProjectID, matchNote(p.by.Project))
		if e.TaskID > 0 {
			target += fmt.Sprintf(" / %s (%d)%s", e.Task, e.TaskID, matchNote(p.by.Task))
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
