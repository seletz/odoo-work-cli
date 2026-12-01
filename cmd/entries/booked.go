package entries

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/output"
)

const ifUnbookedFlagUsage = "book only days without entries; lines of the other days are not written and fail the run"

// booked sums the entries Odoo already has on date and counts them.
func (d *dayEntries) booked(date string) (hours float64, count int, err error) {
	entries, err := d.get(date)
	if err != nil {
		return 0, 0, err
	}
	for _, e := range entries {
		if e.Date == date {
			hours += e.Hours
			count++
		}
	}
	return hours, count, nil
}

// alreadyBooked warns about every day of the batch that has entries.
func alreadyBooked(days []output.BatchDay) []output.Warning {
	warnings := []output.Warning{}
	for _, d := range days {
		if d.AlreadyBooked {
			warnings = append(warnings, output.Warning{Kind: output.WarnAlreadyBooked, Date: d.Date,
				Message: fmt.Sprintf("%s: already booked %s, this adds %s", d.Date, signedHours(d.BookedHours), signedHours(d.Hours))})
		}
	}
	return warnings
}

// printWarnings prints one line per warning.
func printWarnings(w io.Writer, warnings []output.Warning) {
	for _, warn := range warnings {
		_, _ = fmt.Fprintf(w, "Warning: %s\n", warn.Message)
	}
}

// refusedDay is a day --if-unbooked does not book.
type refusedDay struct {
	date   string
	booked float64
	// lines are the batch lines of the day.
	lines []int
}

// refuseBookedDays splits off the proposals of days that already have
// entries (--if-unbooked).
//
// :param days: the entries per day
// :param props: the proposals of the batch
// :returns: the proposals of free days, and the refused days, oldest first
func refuseBookedDays(days *dayEntries, props []proposal) ([]proposal, []refusedDay, error) {
	var free []proposal
	byDate := map[string]*refusedDay{}
	for _, p := range props {
		hours, count, err := days.booked(p.entry.Date)
		if err != nil {
			return nil, nil, err
		}
		if count == 0 {
			free = append(free, p)
			continue
		}
		r := byDate[p.entry.Date]
		if r == nil {
			r = &refusedDay{date: p.entry.Date, booked: hours}
			byDate[p.entry.Date] = r
		}
		r.lines = append(r.lines, p.line)
	}
	refused := make([]refusedDay, 0, len(byDate))
	for _, r := range byDate {
		refused = append(refused, *r)
	}
	slices.SortFunc(refused, func(a, b refusedDay) int { return strings.Compare(a.date, b.date) })
	return free, refused, nil
}

// refusedMessage names the refused days with their booked hours.
func refusedMessage(refused []refusedDay) string {
	names := make([]string, len(refused))
	var lines int
	for i, r := range refused {
		names[i] = fmt.Sprintf("%s already has entries (%s)", r.date, signedHours(r.booked))
		lines += len(r.lines)
	}
	verb := "were"
	if lines == 1 {
		verb = "was"
	}
	return fmt.Sprintf("--if-unbooked: %s; %s %s not booked", strings.Join(names, ", "), lineList(refused), verb)
}

func lineList(refused []refusedDay) string {
	var lines []int
	for _, r := range refused {
		lines = append(lines, r.lines...)
	}
	slices.Sort(lines)
	return lineNumbers(lines)
}

// lineNumbers is "line 1" or "lines 1, 2".
func lineNumbers(lines []int) string {
	s := make([]string, len(lines))
	for i, n := range lines {
		s[i] = fmt.Sprint(n)
	}
	if len(s) == 1 {
		return "line " + s[0]
	}
	return "lines " + strings.Join(s, ", ")
}

// refusedDetails has one detail per refused line.
func refusedDetails(refused []refusedDay) []apperr.Detail {
	var details []apperr.Detail
	for _, r := range refused {
		for _, n := range r.lines {
			details = append(details, apperr.Detail{Line: n, Kind: apperr.KindValidation,
				Message: fmt.Sprintf("not booked: %s already has entries", r.date)})
		}
	}
	return details
}

func sortDetails(details []apperr.Detail) []apperr.Detail {
	slices.SortStableFunc(details, func(a, b apperr.Detail) int { return a.Line - b.Line })
	return details
}

// refusedError is the validation error of a run with refused days. free are
// the proposals of the other days and ids the entries created for them; a
// dry run creates none.
func refusedError(refused []refusedDay, free []proposal, ids []int64, dryRun bool) error {
	msg := refusedMessage(refused)
	details := refusedDetails(refused)
	freeLines := make([]int, len(free))
	for i, p := range free {
		freeLines[i] = p.line
	}
	switch {
	case dryRun:
		msg += "; nothing was written"
		if len(free) > 0 {
			msg += fmt.Sprintf("; without --dry-run, %s would be booked", lineNumbers(freeLines))
		}
	case len(ids) == 0:
		msg += "; nothing was written"
	default:
		refs := make([]string, len(ids))
		for i, id := range ids {
			refs[i] = fmt.Sprintf("%d (line %d)", id, free[i].line)
			details = append(details, apperr.Detail{Line: free[i].line, EntryID: id, Message: "created"})
		}
		msg += fmt.Sprintf("; %s %s created", entryRefs(refs), wasWere(len(refs)))
	}
	return apperr.WithDetails(apperr.New(apperr.KindValidation, "%s", msg), sortDetails(details))
}

// withRefused adds the refused days to the error of a failed write.
func withRefused(err error, refused []refusedDay) error {
	var e *apperr.Error
	if len(refused) == 0 || !errors.As(err, &e) {
		return err
	}
	e.Msg += "; " + refusedMessage(refused)
	e.Details = sortDetails(append(e.Details, refusedDetails(refused)...))
	return e
}
