package output

import "github.com/seletz/odoo-work-cli/internal/daysummary"

// NewDay converts a daysummary.Day.
//
// :param d: the day
// :returns: the JSON shape
func NewDay(d daysummary.Day) Day {
	out := Day{
		Date:            d.Date.Format("2006-01-02"),
		Periods:         make([]Attendance, 0, len(d.Periods)),
		Groups:          make([]DayGroup, 0, len(d.Groups)),
		AttendedHours:   d.Attended,
		AttendedMinutes: minutes(d.Attended),
		BookedHours:     d.Booked,
		BookedMinutes:   minutes(d.Booked),
		UnbookedHours:   d.Unbooked(),
	}
	// Of the rounded totals, so the three minute values always add up.
	out.UnbookedMinutes = out.AttendedMinutes - out.BookedMinutes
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
