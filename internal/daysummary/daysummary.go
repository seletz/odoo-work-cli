// Package daysummary combines attendance records and timesheet entries
// into one summary per calendar day.
package daysummary

import (
	"cmp"
	"slices"
	"time"

	"github.com/seletz/odoo-work-cli/internal/odoo"
)

// Group is the timesheet entries of one project and task on a day.
type Group struct {
	ProjectID int64
	Project   string
	TaskID    int64
	Task      string
	Hours     float64
	Entries   []odoo.TimesheetEntry
}

// Day is the summary of one calendar day.
type Day struct {
	Date     time.Time
	Periods  []odoo.AttendanceRecord
	Groups   []Group
	Attended float64
	Booked   float64
}

// Unbooked returns the attended time that is not booked: attended minus
// booked hours. It is negative when more is booked than attended.
//
// :returns: the hours
func (d Day) Unbooked() float64 { return d.Attended - d.Booked }

// Build returns one Day for every calendar day from since to until.
//
// A record belongs to the day of its check-in, as in clock list. Today also
// holds a still-running record of an earlier day, as clock status does, so
// the summary of a day does not depend on the range it is built in.
// Attended hours are counted as by clock status: worked_hours of closed
// records (which Odoo computes without the lunch break) plus the time until
// now of a running one.
//
// :param since: first day, local midnight
// :param until: last day, local midnight
// :param records: attendance records covering the range, in any order
// :param entries: timesheet entries covering the range, in any order
// :param now: the current time
// :returns: the days, oldest first
func Build(since, until time.Time, records []odoo.AttendanceRecord, entries []odoo.TimesheetEntry, now time.Time) []Day {
	loc := since.Location()
	today := dateOf(now.In(loc))

	records = slices.Clone(records)
	slices.SortStableFunc(records, func(a, b odoo.AttendanceRecord) int { return a.CheckIn.Compare(b.CheckIn) })

	var days []Day
	for date := since; !date.After(until); date = date.AddDate(0, 0, 1) {
		key := dateOf(date)
		d := Day{Date: date}
		for _, r := range records {
			checkIn := dateOf(r.CheckIn.In(loc))
			if checkIn == key || (key == today && checkIn < today && r.CheckOut == nil) {
				d.Periods = append(d.Periods, r)
			}
		}
		var booked []odoo.TimesheetEntry
		for _, e := range entries {
			if e.Date == key {
				booked = append(booked, e)
				d.Booked += e.Hours
			}
		}
		d.Groups = groups(booked)
		d.Attended = odoo.SumAttendanceHours(d.Periods, now)
		days = append(days, d)
	}
	return days
}

// dateOf formats the calendar day of t as YYYY-MM-DD.
func dateOf(t time.Time) string { return t.Format("2006-01-02") }

// groups sorts entries by project and task name (IDs break ties, then the
// entry ID) and joins the entries of the same project and task.
func groups(entries []odoo.TimesheetEntry) []Group {
	slices.SortFunc(entries, func(a, b odoo.TimesheetEntry) int {
		return cmp.Or(
			cmp.Compare(a.Project, b.Project), cmp.Compare(a.ProjectID, b.ProjectID),
			cmp.Compare(a.Task, b.Task), cmp.Compare(a.TaskID, b.TaskID),
			cmp.Compare(a.ID, b.ID))
	})
	var out []Group
	for _, e := range entries {
		n := len(out)
		if n == 0 || out[n-1].ProjectID != e.ProjectID || out[n-1].TaskID != e.TaskID {
			out = append(out, Group{ProjectID: e.ProjectID, Project: e.Project, TaskID: e.TaskID, Task: e.Task})
			n++
		}
		out[n-1].Hours += e.Hours
		out[n-1].Entries = append(out[n-1].Entries, e)
	}
	return out
}
