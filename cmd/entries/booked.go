package entries

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/output"
)

const ifUnbookedFlagUsage = "write nothing, and fail, when any day already has entries"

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

// requireUnbooked is the check of --if-unbooked: no day of the batch may
// have entries already.
//
// :param days: the entries per day
// :param props: the proposals of the batch
// :returns: nil, or a validation error naming every booked day with its
//
//	booked hours, with one detail per day, oldest first
func requireUnbooked(days *dayEntries, props []proposal) error {
	lines := map[string][]int{}
	for _, p := range props {
		lines[p.entry.Date] = append(lines[p.entry.Date], p.line)
	}
	var names []string
	var details []apperr.Detail
	for _, date := range slices.Sorted(maps.Keys(lines)) {
		hours, count, err := days.booked(date)
		if err != nil {
			return err
		}
		if count == 0 {
			continue
		}
		booked := fmt.Sprintf("%s already has entries (%s booked)", date, signedHours(hours))
		names = append(names, booked)
		details = append(details, apperr.Detail{Line: lines[date][0], Date: date, Kind: apperr.KindValidation,
			Message: booked + "; not written: " + lineNumbers(lines[date])})
	}
	if len(names) == 0 {
		return nil
	}
	return apperr.WithDetails(apperr.New(apperr.KindValidation, "--if-unbooked: %s; nothing was written", strings.Join(names, ", ")), details)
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
