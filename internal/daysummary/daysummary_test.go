package daysummary

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/seletz/odoo-work-cli/internal/odoo"
)

// at parses "YYYY-MM-DD HH:MM" as local time.
func at(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func closed(t *testing.T, id int64, in, out string, worked float64) odoo.AttendanceRecord {
	t.Helper()
	o := at(t, out)
	return odoo.AttendanceRecord{ID: id, CheckIn: at(t, in), CheckOut: &o, WorkedHours: worked}
}

func running(t *testing.T, id int64, in string) odoo.AttendanceRecord {
	t.Helper()
	return odoo.AttendanceRecord{ID: id, CheckIn: at(t, in)}
}

// periodIDs renders the periods of each day as "date:id,id".
func periodIDs(days []Day) string {
	var out []string
	for _, d := range days {
		var ids []string
		for _, p := range d.Periods {
			ids = append(ids, fmt.Sprint(p.ID))
		}
		out = append(out, d.Date.Format("01-02")+":"+strings.Join(ids, ","))
	}
	return strings.Join(out, " ")
}

func TestBuildAttributesPeriods(t *testing.T) {
	now := "2026-07-16 10:00"
	tests := []struct {
		name         string
		since, until string
		records      []odoo.AttendanceRecord
		want         string
	}{
		{
			name: "day without records", since: "2026-07-14", until: "2026-07-14",
			want: "07-14:",
		},
		{
			name: "check-in order, one block per day, empty days kept", since: "2026-07-13", until: "2026-07-15",
			records: []odoo.AttendanceRecord{
				closed(t, 2, "2026-07-15 13:00", "2026-07-15 17:00", 4),
				closed(t, 1, "2026-07-15 08:00", "2026-07-15 12:00", 4),
				closed(t, 3, "2026-07-13 08:00", "2026-07-13 12:00", 4),
			},
			want: "07-13:3 07-14: 07-15:1,2",
		},
		{
			name: "overnight record counts on its check-in day", since: "2026-07-13", until: "2026-07-14",
			records: []odoo.AttendanceRecord{closed(t, 1, "2026-07-13 22:00", "2026-07-14 01:30", 3.5)},
			want:    "07-13:1 07-14:",
		},
		{
			name: "today includes a running record of an earlier day, as clock status", since: "2026-07-16", until: "2026-07-16",
			records: []odoo.AttendanceRecord{running(t, 1, "2026-07-15 22:00")},
			want:    "07-16:1",
		},
		{
			name: "a day is the same inside a range", since: "2026-07-15", until: "2026-07-16",
			records: []odoo.AttendanceRecord{running(t, 1, "2026-07-15 22:00")},
			want:    "07-15:1 07-16:1",
		},
		{
			name: "past days do not collect a running record of an earlier day", since: "2026-07-14", until: "2026-07-15",
			records: []odoo.AttendanceRecord{running(t, 1, "2026-07-10 08:00")},
			want:    "07-14: 07-15:",
		},
		{
			name: "records outside the range are dropped", since: "2026-07-14", until: "2026-07-14",
			records: []odoo.AttendanceRecord{closed(t, 1, "2026-07-13 08:00", "2026-07-13 12:00", 4)},
			want:    "07-14:",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			days := Build(at(t, tt.since+" 00:00"), at(t, tt.until+" 00:00"), tt.records, nil, at(t, now))
			if got := periodIDs(days); got != tt.want {
				t.Errorf("periods = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildTotals(t *testing.T) {
	now := "2026-07-14 15:00"
	entry := func(id int64, hours float64) odoo.TimesheetEntry {
		return odoo.TimesheetEntry{ID: id, Date: "2026-07-14", ProjectID: 1, Hours: hours}
	}
	tests := []struct {
		name                       string
		records                    []odoo.AttendanceRecord
		entries                    []odoo.TimesheetEntry
		attended, booked, unbooked float64
	}{
		{name: "empty"},
		{
			// Odoo's worked_hours excludes lunch: 08:00-17:00 is 8 hours.
			name:     "closed records count worked_hours, not the span",
			records:  []odoo.AttendanceRecord{closed(t, 1, "2026-07-14 08:00", "2026-07-14 17:00", 8)},
			entries:  []odoo.TimesheetEntry{entry(1, 5), entry(2, 1.5)},
			attended: 8, booked: 6.5, unbooked: 1.5,
		},
		{
			name:     "a running record counts the time until now",
			records:  []odoo.AttendanceRecord{closed(t, 1, "2026-07-14 08:00", "2026-07-14 12:00", 4), running(t, 2, "2026-07-14 13:00")},
			attended: 6, unbooked: 6,
		},
		{
			name:    "more booked than attended is negative",
			entries: []odoo.TimesheetEntry{entry(1, 2)},
			booked:  2, unbooked: -2,
		},
		{
			name:    "entries of other days are not counted",
			entries: []odoo.TimesheetEntry{{ID: 1, Date: "2026-07-13", Hours: 3}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			day := at(t, "2026-07-14 00:00")
			d := Build(day, day, tt.records, tt.entries, at(t, now))[0]
			for _, c := range []struct {
				what      string
				got, want float64
			}{{"attended", d.Attended, tt.attended}, {"booked", d.Booked, tt.booked}, {"unbooked", d.Unbooked(), tt.unbooked}} {
				if math.Abs(c.got-c.want) > 1e-9 {
					t.Errorf("%s = %v, want %v", c.what, c.got, c.want)
				}
			}
		})
	}
}

func TestBuildGroupsByProjectAndTask(t *testing.T) {
	e := func(id, project int64, projectName string, task int64, taskName string, hours float64) odoo.TimesheetEntry {
		return odoo.TimesheetEntry{ID: id, Date: "2026-07-14", ProjectID: project, Project: projectName,
			TaskID: task, Task: taskName, Hours: hours}
	}
	day := at(t, "2026-07-14 00:00")
	d := Build(day, day, nil, []odoo.TimesheetEntry{
		e(9, 2, "Beta", 21, "Support", 1),
		e(8, 1, "Alpha", 12, "Review", 0.5),
		e(7, 1, "Alpha", 11, "Design", 2),
		e(6, 1, "Alpha", 12, "Review", 0.25),
		e(5, 1, "Alpha", 0, "", 1),
		// Same names, different IDs: separate groups.
		e(4, 3, "Beta", 31, "Support", 1),
	}, day)[0]

	var got []string
	for _, g := range d.Groups {
		var ids []string
		for _, x := range g.Entries {
			ids = append(ids, fmt.Sprint(x.ID))
		}
		got = append(got, fmt.Sprintf("%d/%d %s/%s %.2f [%s]", g.ProjectID, g.TaskID, g.Project, g.Task, g.Hours, strings.Join(ids, ",")))
	}
	want := []string{
		"1/0 Alpha/ 1.00 [5]",
		"1/11 Alpha/Design 2.00 [7]",
		"1/12 Alpha/Review 0.75 [6,8]",
		"2/21 Beta/Support 1.00 [9]",
		"3/31 Beta/Support 1.00 [4]",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("groups:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestBuildAcrossDST: one block per calendar day, also over the switch to
// summer time.
func TestBuildAcrossDST(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	since := time.Date(2026, 3, 28, 0, 0, 0, 0, loc)
	until := time.Date(2026, 3, 30, 0, 0, 0, 0, loc)
	if got, want := periodIDs(Build(since, until, nil, nil, since)), "03-28: 03-29: 03-30:"; got != want {
		t.Errorf("days = %q, want %q", got, want)
	}
}

// TestBuildRunningPeriodHours: a running period carries its hours until now,
// so the periods add up to the attended hours.
func TestBuildRunningPeriodHours(t *testing.T) {
	tests := []struct {
		name    string
		checkIn string
		want    float64
	}{
		{name: "elapsed until now", checkIn: "2026-07-14 13:30", want: 1.5},
		// Within the minute of clock skew that clock in --at allows.
		{name: "check-in slightly in the future is zero", checkIn: "2026-07-14 15:01", want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			day := at(t, "2026-07-14 00:00")
			records := []odoo.AttendanceRecord{running(t, 1, tt.checkIn)}
			d := Build(day, day, records, nil, at(t, "2026-07-14 15:00"))[0]
			if got := d.Periods[0].WorkedHours; math.Abs(got-tt.want) > 1e-9 {
				t.Errorf("period worked hours = %v, want %v", got, tt.want)
			}
			if math.Abs(d.Attended-tt.want) > 1e-9 {
				t.Errorf("attended = %v, want %v", d.Attended, tt.want)
			}
			if records[0].WorkedHours != 0 {
				t.Errorf("Build changed the caller's record: %v", records[0].WorkedHours)
			}
		})
	}
}

func TestOverbooked(t *testing.T) {
	tests := []struct {
		name             string
		attended, booked float64
		minutes          int64
		over             bool
	}{
		{name: "balanced", attended: 8, booked: 8},
		{name: "time left", attended: 8, booked: 7.5, minutes: 30},
		{name: "overbooked", attended: 1, booked: 1.25, minutes: -15, over: true},
		{name: "float noise is balanced", attended: 0.3, booked: 0.1 + 0.2},
		{name: "less than half a minute is balanced", attended: 7.999, booked: 8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Totals{Attended: tt.attended, Booked: tt.booked}
			if s.UnbookedMinutes() != tt.minutes || s.Overbooked() != tt.over {
				t.Errorf("minutes %d overbooked %v, want %d %v", s.UnbookedMinutes(), s.Overbooked(), tt.minutes, tt.over)
			}
		})
	}
}

func TestSumAndNonEmpty(t *testing.T) {
	days := Build(at(t, "2026-07-13 00:00"), at(t, "2026-07-16 00:00"),
		[]odoo.AttendanceRecord{closed(t, 1, "2026-07-13 08:00", "2026-07-13 12:00", 4)},
		[]odoo.TimesheetEntry{{ID: 1, Date: "2026-07-13", Hours: 1}, {ID: 2, Date: "2026-07-15", Hours: 5}},
		at(t, "2026-07-20 00:00"))

	if got := Sum(days); got.Attended != 4 || got.Booked != 6 || got.Unbooked() != -2 {
		t.Errorf("sum = %+v", got)
	}
	// A day with only records or only entries is not empty.
	if got, want := periodIDs(NonEmpty(days)), "07-13:1 07-15:"; got != want {
		t.Errorf("non-empty days = %q, want %q", got, want)
	}
	if len(days) != 4 {
		t.Errorf("NonEmpty changed its argument: %d days", len(days))
	}
}
