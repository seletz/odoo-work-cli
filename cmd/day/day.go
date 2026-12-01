// Package day implements the day command: attendance, timesheet entries
// and the unbooked time of a day.
package day

import (
	"fmt"
	"io"
	"math"
	"time"

	"github.com/seletz/odoo-work-cli/cmd/clock"
	"github.com/seletz/odoo-work-cli/internal/app"
	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/daysummary"
	"github.com/seletz/odoo-work-cli/internal/manual"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/parsing"
	"github.com/spf13/cobra"
)

// maxDays bounds --since/--until, so a mistyped year cannot print blocks
// for centuries.
const maxDays = 366

// options are the flags of day that select what is summarized.
type options struct {
	date, since, until, week string
	totals, skipEmpty        bool
}

// isRange reports whether the flags ask for a range, which decides the
// shape of the output, even for a range of one day.
func (o options) isRange() bool { return o.since != "" || o.week != "" }

// resolve validates the flags and returns the first and last day to
// summarize, at local midnight. With no flag that is today; --until
// defaults to today; a week runs from Monday to Sunday.
func (o options) resolve(now time.Time) (time.Time, time.Time, error) {
	var zero time.Time
	invalid := func(format string, args ...any) (time.Time, time.Time, error) {
		return zero, zero, apperr.New(apperr.KindValidation, format, args...)
	}
	switch {
	case o.week != "" && (o.date != "" || o.since != "" || o.until != ""):
		return invalid("--week cannot be combined with --date, --since or --until")
	case o.date != "" && (o.since != "" || o.until != ""):
		return invalid("--date cannot be combined with --since or --until")
	case o.until != "" && o.since == "":
		return invalid("--until needs --since")
	case o.totals && !o.isRange():
		return invalid("--totals needs a range: --since or --week")
	case o.skipEmpty && !o.isRange():
		return invalid("--skip-empty needs a range: --since or --week")
	}
	if o.week != "" {
		monday, err := parsing.ParseWeekMonday(o.week)
		if err != nil {
			return zero, zero, apperr.Wrap(apperr.KindValidation, err)
		}
		return monday, monday.AddDate(0, 0, 6), nil
	}
	if o.since == "" {
		d, err := parsing.ParseDay(o.date, now)
		if err != nil {
			return zero, zero, apperr.Wrap(apperr.KindValidation, err)
		}
		return d, d, nil
	}
	first, err := parsing.ParseDay(o.since, now)
	if err != nil {
		return zero, zero, apperr.Wrap(apperr.KindValidation, err)
	}
	last, err := parsing.ParseDay(o.until, now)
	if err != nil {
		return zero, zero, apperr.Wrap(apperr.KindValidation, err)
	}
	if last.Before(first) {
		return invalid("the range ends on %s, before it starts on %s",
			last.Format("2006-01-02"), first.Format("2006-01-02"))
	}
	if last.After(first.AddDate(0, 0, maxDays-1)) {
		return invalid("the range is longer than %d days", maxDays)
	}
	return first, last, nil
}

// hhmm formats hours as H:MM, also zero and negative values (which
// tui.FormatHours does not).
func hhmm(hours float64) string {
	m := int(math.Round(hours * 60))
	sign := ""
	if m < 0 {
		sign, m = "-", -m
	}
	return fmt.Sprintf("%s%d:%02d", sign, m/60, m%60)
}

// writeTotals prints the attended and booked time and what is left to book,
// or by how much the booked time exceeds the attended time.
func writeTotals(w io.Writer, t daysummary.Totals) {
	rest, hours := "Unbooked:", float64(t.UnbookedMinutes())/60
	if t.Overbooked() {
		rest, hours = "Overbooked:", -hours
	}
	for _, line := range []struct {
		label string
		hours float64
	}{{"Attended:", t.Attended}, {"Booked:", t.Booked}, {rest, hours}} {
		_, _ = fmt.Fprintf(w, "%-11s %5s\n", line.label, hhmm(line.hours))
	}
}

// writeDay prints the block of one day.
func writeDay(w io.Writer, d daysummary.Day) {
	_, _ = fmt.Fprintf(w, "%s\n\n", d.Date.Format("Monday 2006-01-02"))

	if len(d.Periods) == 0 {
		_, _ = fmt.Fprintln(w, "Attendance: none")
	} else {
		_, _ = fmt.Fprintln(w, "Attendance:")
		_, _ = fmt.Fprintf(w, "  %-16s %-16s %s\n", "Check In", "Check Out", "Duration")
		for _, p := range d.Periods {
			in := p.CheckIn.Local()
			checkIn := in.Format("15:04")
			if in.Format("2006-01-02") != d.Date.Format("2006-01-02") {
				checkIn = in.Format("2006-01-02 15:04")
			}
			duration := hhmm(p.WorkedHours)
			if p.CheckOut == nil {
				duration += " (running)"
			}
			_, _ = fmt.Fprintf(w, "  %-16s %-16s %s\n", checkIn, clock.FormatCheckOut(&p), duration)
		}
	}

	if len(d.Groups) == 0 {
		_, _ = fmt.Fprint(w, "\nTimesheets: none\n")
	} else {
		_, _ = fmt.Fprint(w, "\nTimesheets:\n")
		for _, g := range d.Groups {
			name := g.Project
			if g.Task != "" {
				name += " / " + g.Task
			}
			_, _ = fmt.Fprintf(w, "  %s  %s\n", hhmm(g.Hours), name)
			for _, e := range g.Entries {
				_, _ = fmt.Fprintf(w, "        %s  #%d  %s\n", hhmm(e.Hours), e.ID, e.Name)
			}
		}
	}

	_, _ = fmt.Fprintln(w)
	writeTotals(w, d.Totals)
}

// writeTable prints one block per day and, for --totals, the total of the
// range from first to last.
func writeTable(w io.Writer, days []daysummary.Day, o options, first, last time.Time) {
	for i, d := range days {
		if i > 0 {
			_, _ = fmt.Fprintln(w)
		}
		writeDay(w, d)
	}
	if len(days) == 0 {
		_, _ = fmt.Fprintln(w, "No days with attendance or entries.")
	}
	if o.totals {
		_, _ = fmt.Fprintf(w, "\nTotal %s to %s\n\n", first.Format("2006-01-02"), last.Format("2006-01-02"))
		writeTotals(w, daysummary.Sum(days))
	}
}

// CMD returns the day command.
//
// :param deps: the runtime dependencies
// :returns: the command
func CMD(deps *app.Deps) *cobra.Command {
	var o options

	cmd := &cobra.Command{
		Use:   "day",
		Short: "Summarize a day: attendance, timesheets and the unbooked time",
		Long: `Summarize one day (--date, default today) or a range: every day from
--since to --until (default today, at most 366 days), or Monday to Sunday of
an ISO week (--week). For each day: the attendance periods, your timesheet
entries grouped by project and task with subtotals, and the totals. Unbooked
is attended minus booked time. When more is booked than attended, the day is
overbooked. Use it to check a day before and after booking, and over a range
to find forgotten days and double bookings.

With a range, --skip-empty leaves out the days that have neither attendance
periods nor entries, and --totals adds the total of all days. The total is
net: an overbooked day offsets unbooked time of another.

A record belongs to the day of its check-in, as in clock list. Today also
shows a still-running record of an earlier day, as clock status does.
Attended time is counted as by clock status: Odoo's worked hours of closed
records, which exclude the lunch break of the working calendar, plus the
time until now of a running record, which is also the duration of that
period. The [models.timesheet] filters of the
configuration apply, as for entries: entries they hide are not counted as
booked.

Validation errors: more than one of --date, --since/--until and --week,
--until without --since, and --totals or --skip-empty without a range.`,
		Example: `  # One day
  odoo-work-cli day --date 2026-04-08

  # Several days, one block each
  odoo-work-cli day --since 2026-04-07 --until 2026-04-08

  # The days of a week that have data, and the week's total
  odoo-work-cli day --week 2026-W14 --skip-empty --totals

  # One day as JSON, e.g. to read unbooked_hours
  odoo-work-cli day --date 2026-04-08 --json`,
		Annotations: map[string]string{
			manual.Group:   manual.GroupTimesheets,
			manual.Secrets: "api",
			manual.Synopsis: `odoo-work-cli day [--date YYYY-MM-DD] [--json | --format FORMAT]
odoo-work-cli day --since YYYY-MM-DD [--until YYYY-MM-DD] [--totals] [--skip-empty] [--json | --format FORMAT]
odoo-work-cli day --week YYYY-Www [--totals] [--skip-empty] [--json | --format FORMAT]`,
			manual.Output: `One block per day, oldest first: the weekday and date; the attendance
periods with Check In, Check Out (--:-- while running) and Duration
("(running)" for a running record); the timesheet entries under a line per
project and task with its subtotal, each with hours, ID and description;
then Attended, Booked and Unbooked, all H:MM. When more is booked than
attended, "Overbooked: H:MM" replaces the Unbooked line. With --totals a
"Total FIRST to LAST" block of the same three lines follows. When
--skip-empty leaves no day, "No days with attendance or entries."

With --json one day object; with --since or --week an array of day objects
(also for a single day); with --totals instead an object
{"days": [...], "total": {...}}, where days holds day objects and total the
fields attended_, booked_ and unbooked_ hours and minutes, and overbooked
(day_totals.schema.json).`,
			manual.Schemas: "day",
			manual.SeeAlso: "odoo-work-cli entries, odoo-work-cli clock list, odoo-work-cli clock status, how-to/20-book-time.md, explanation/attendance-model.md",
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := output.FormatOf(cmd)
			if err != nil {
				return err
			}
			now := time.Now()
			first, last, err := o.resolve(now)
			if err != nil {
				return err
			}
			client, err := deps.RequireClient()
			if err != nil {
				return err
			}
			records, err := client.ListAttendance(first.UTC(), last.AddDate(0, 0, 1).UTC())
			if err != nil {
				return err
			}
			entries, err := client.ListTimesheets(first.Format("2006-01-02"), last.Format("2006-01-02"))
			if err != nil {
				return err
			}
			days := daysummary.Build(first, last, records, entries, now)
			if o.skipEmpty {
				days = daysummary.NonEmpty(days)
			}

			w := cmd.OutOrStdout()
			if !format.IsMachine() {
				writeTable(w, days, o, first, last)
				return nil
			}
			// The shape follows the flags, not the number of days.
			switch {
			case o.totals:
				return output.WriteObject(w, format, output.DayRange{
					Days: output.NewDays(days), Total: output.NewDayTotals(daysummary.Sum(days)),
				})
			case o.isRange():
				return output.WriteList(w, format, output.NewDays(days))
			}
			return output.WriteObject(w, format, output.NewDay(days[0]))
		},
	}

	cmd.Flags().StringVar(&o.date, "date", "", "day to summarize, `YYYY-MM-DD`")
	cmd.Flags().StringVar(&o.since, "since", "", "first day of a range, `YYYY-MM-DD`")
	cmd.Flags().StringVar(&o.until, "until", "", "last day of the range, `YYYY-MM-DD`; needs --since")
	cmd.Flags().StringVar(&o.week, "week", "", "ISO week to summarize as a range, `YYYY-Www`")
	cmd.Flags().BoolVar(&o.totals, "totals", false, "add the total of the range; needs --since or --week")
	cmd.Flags().BoolVar(&o.skipEmpty, "skip-empty", false, "leave out days without attendance and entries; needs --since or --week")
	manual.SetFlagDefault(cmd.Flags(), "date", "today")
	manual.SetFlagDefault(cmd.Flags(), "until", "today with --since")
	output.AddFlags(cmd.Flags())
	return cmd
}
