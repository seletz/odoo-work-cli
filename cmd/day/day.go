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

// resolveRange turns the --date/--since/--until flags into the first and
// last day to summarize, at local midnight. With no flag that is today;
// --until defaults to today.
func resolveRange(date, since, until string, now time.Time) (time.Time, time.Time, error) {
	var zero time.Time
	if date != "" && (since != "" || until != "") {
		return zero, zero, apperr.New(apperr.KindValidation, "--date cannot be combined with --since or --until")
	}
	if until != "" && since == "" {
		return zero, zero, apperr.New(apperr.KindValidation, "--until needs --since")
	}
	if since == "" {
		d, err := parsing.ParseDay(date, now)
		if err != nil {
			return zero, zero, apperr.Wrap(apperr.KindValidation, err)
		}
		return d, d, nil
	}
	first, err := parsing.ParseDay(since, now)
	if err != nil {
		return zero, zero, apperr.Wrap(apperr.KindValidation, err)
	}
	last, err := parsing.ParseDay(until, now)
	if err != nil {
		return zero, zero, apperr.Wrap(apperr.KindValidation, err)
	}
	if last.Before(first) {
		return zero, zero, apperr.New(apperr.KindValidation, "the range ends on %s, before it starts on %s",
			last.Format("2006-01-02"), first.Format("2006-01-02"))
	}
	if last.After(first.AddDate(0, 0, maxDays-1)) {
		return zero, zero, apperr.New(apperr.KindValidation, "the range is longer than %d days", maxDays)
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

// writeDay prints the block of one day. now is used for the duration of a
// running period.
func writeDay(w io.Writer, d daysummary.Day, now time.Time) {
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
				duration = hhmm(now.Sub(p.CheckIn).Hours()) + " (running)"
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
	for _, t := range []struct {
		label string
		hours float64
	}{{"Attended:", d.Attended}, {"Booked:", d.Booked}, {"Unbooked:", d.Unbooked()}} {
		_, _ = fmt.Fprintf(w, "%-9s %5s\n", t.label, hhmm(t.hours))
	}
}

// CMD returns the day command.
//
// :param deps: the runtime dependencies
// :returns: the command
func CMD(deps *app.Deps) *cobra.Command {
	var date, since, until string

	cmd := &cobra.Command{
		Use:   "day",
		Short: "Summarize a day: attendance, timesheets and the unbooked time",
		Long: `Summarize one day (--date, default today) or every day from --since to
--until (default today, at most 366 days): the attendance periods, your
timesheet entries grouped by project and task with subtotals, and the
totals. Unbooked is attended minus booked time; it is negative when more is
booked than attended. Use it to check a day before and after booking, and
over a range to find forgotten days and double bookings.

A record belongs to the day of its check-in, as in clock list. Today also
shows a still-running record of an earlier day, as clock status does.
Attended time is counted as by clock status: Odoo's worked hours of closed
records, which exclude the lunch break of the working calendar, plus the
time until now of a running record. The [models.timesheet] filters of the
configuration apply, as for entries: entries they hide are not counted as
booked.

--date together with --since or --until, and --until without --since, are
validation errors.`,
		Example: `  # One day
  odoo-work-cli day --date 2026-04-08

  # Several days, one block each
  odoo-work-cli day --since 2026-04-07 --until 2026-04-08

  # One day as JSON, e.g. to read unbooked_hours
  odoo-work-cli day --date 2026-04-08 --json`,
		Annotations: map[string]string{
			manual.Group:    manual.GroupTimesheets,
			manual.Synopsis: "odoo-work-cli day [--date YYYY-MM-DD | --since YYYY-MM-DD [--until YYYY-MM-DD]] [--json | --format FORMAT]",
			manual.Output: `One block per day, oldest first: the weekday and date; the attendance
periods with Check In, Check Out (--:-- while running) and Duration
("(running)" for a running record); the timesheet entries under a line per
project and task with its subtotal, each with hours, ID and description;
then Attended, Booked and Unbooked, all H:MM.

With --json one day object, with --since an array of day objects (also for
a single day).`,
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
			first, last, err := resolveRange(date, since, until, now)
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

			w := cmd.OutOrStdout()
			if format.IsMachine() {
				// The shape follows the flags, not the number of days.
				if since == "" {
					return output.WriteObject(w, format, output.NewDay(days[0]))
				}
				items := make([]output.Day, 0, len(days))
				for _, d := range days {
					items = append(items, output.NewDay(d))
				}
				return output.WriteList(w, format, items)
			}
			for i, d := range days {
				if i > 0 {
					_, _ = fmt.Fprintln(w)
				}
				writeDay(w, d, now)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&date, "date", "", "day to summarize, `YYYY-MM-DD`")
	cmd.Flags().StringVar(&since, "since", "", "first day of a range, `YYYY-MM-DD`")
	cmd.Flags().StringVar(&until, "until", "", "last day of the range, `YYYY-MM-DD`; needs --since")
	manual.SetFlagDefault(cmd.Flags(), "date", "today")
	manual.SetFlagDefault(cmd.Flags(), "until", "today with --since")
	output.AddFlags(cmd.Flags())
	return cmd
}
