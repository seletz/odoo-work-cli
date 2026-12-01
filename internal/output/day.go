package output

import "github.com/seletz/odoo-work-cli/internal/daysummary"

// NewDay converts a daysummary.Day.
//
// :param d: the day
// :returns: the JSON shape
func NewDay(d daysummary.Day) Day {
	out := Day{
		Date:      d.Date.Format("2006-01-02"),
		Periods:   make([]Attendance, 0, len(d.Periods)),
		Groups:    make([]DayGroup, 0, len(d.Groups)),
		DayTotals: NewDayTotals(d.Totals),
	}
	for _, p := range d.Periods {
		out.Periods = append(out.Periods, NewAttendance(p))
	}
	for _, g := range d.Groups {
		out.Groups = append(out.Groups, DayGroup{
			ProjectID: optID(g.ProjectID), Project: optString(g.Project),
			TaskID: optID(g.TaskID), Task: optString(g.Task),
			Hours: g.Hours, Minutes: minutes(g.Hours),
			Entries: NewEntries(g.Entries),
		})
	}
	return out
}

// NewDays converts a list of days; never returns nil.
//
// :param ds: the days
// :returns: the JSON shapes
func NewDays(ds []daysummary.Day) []Day {
	out := make([]Day, 0, len(ds))
	for _, d := range ds {
		out = append(out, NewDay(d))
	}
	return out
}

// NewDayTotals converts daysummary.Totals.
//
// :param t: the totals
// :returns: the JSON shape
func NewDayTotals(t daysummary.Totals) DayTotals {
	return DayTotals{
		AttendedHours: t.Attended, AttendedMinutes: minutes(t.Attended),
		BookedHours: t.Booked, BookedMinutes: minutes(t.Booked),
		UnbookedHours: t.Unbooked(), UnbookedMinutes: t.UnbookedMinutes(),
		Overbooked: t.Overbooked(),
	}
}
