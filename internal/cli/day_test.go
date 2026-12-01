package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/odoo/odootest"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/output/outputtest"
)

func TestDay_JSON(t *testing.T) {
	code, out, stderr := execute(t, fakeSetup(populated()), "day", "--date", "2026-07-14", "--json")
	if code != 0 {
		t.Fatalf("exit %d, stdout %s, stderr %s", code, out, stderr)
	}
	outputtest.AssertObject(t, output.SchemaDay, out)

	var got output.Day
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got.Date != "2026-07-14" || len(got.Periods) != 1 || got.Periods[0].ID != 20 {
		t.Errorf("date %s, periods %+v", got.Date, got.Periods)
	}
	if len(got.Groups) != 1 || got.Groups[0].Minutes != 90 || len(got.Groups[0].Entries) != 1 || got.Groups[0].Entries[0].ID != 11 {
		t.Errorf("groups %+v", got.Groups)
	}
	if got.AttendedHours != 4 || got.BookedHours != 1.5 || got.UnbookedHours != 2.5 {
		t.Errorf("hours %v - %v = %v, want 4 - 1.5 = 2.5", got.AttendedHours, got.BookedHours, got.UnbookedHours)
	}
	if got.AttendedMinutes != 240 || got.BookedMinutes != 90 || got.UnbookedMinutes != 150 {
		t.Errorf("minutes %d - %d = %d", got.AttendedMinutes, got.BookedMinutes, got.UnbookedMinutes)
	}
}

func TestDay_Shapes(t *testing.T) {
	tests := []struct {
		name      string
		setup     setupFunc
		args      []string
		shape     shape
		wantItems int
	}{
		{name: "today by default", setup: fakeSetup(&odootest.Fake{}), args: []string{"day", "--json"}, shape: object},
		{name: "empty day has empty arrays", setup: fakeSetup(&odootest.Fake{}), args: []string{"day", "--date", "2026-07-01", "--json"}, shape: object},
		{name: "range is an array, one per day", setup: fakeSetup(populated()), args: []string{"day", "--since", "2026-07-13", "--until", "2026-07-15", "--json"}, shape: list, wantItems: 3},
		{name: "range of one day is an array", setup: fakeSetup(populated()), args: []string{"day", "--since", "2026-07-14", "--until", "2026-07-14", "--json"}, shape: list, wantItems: 1},
		{name: "since without until ends today", setup: fakeSetup(&odootest.Fake{}), args: []string{"day", "--since", time.Now().AddDate(0, 0, -1).Format("2006-01-02"), "--json"}, shape: list, wantItems: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, stderr := execute(t, tt.setup, tt.args...)
			if code != 0 {
				t.Fatalf("exit %d, stdout %s, stderr %s", code, out, stderr)
			}
			if tt.shape == object {
				outputtest.AssertObject(t, output.SchemaDay, out)
				for _, want := range []string{`"periods": []`, `"groups": []`} {
					if !strings.Contains(string(out), want) {
						t.Errorf("output lacks %s:\n%s", want, out)
					}
				}
				return
			}
			if n := outputtest.AssertList(t, output.SchemaDay, out); n != tt.wantItems {
				t.Errorf("got %d days, want %d", n, tt.wantItems)
			}
		})
	}
}

func TestDay_InvalidFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"bad date", []string{"--date", "nope"}, "expected YYYY-MM-DD"},
		{"bad since", []string{"--since", "nope"}, "expected YYYY-MM-DD"},
		{"bad until", []string{"--since", "2026-07-01", "--until", "nope"}, "expected YYYY-MM-DD"},
		{"date with since", []string{"--date", "2026-07-01", "--since", "2026-07-01"}, "--date"},
		{"date with until", []string{"--date", "2026-07-01", "--until", "2026-07-01"}, "--date"},
		{"until without since", []string{"--until", "2026-07-01"}, "--since"},
		{"reversed", []string{"--since", "2026-07-02", "--until", "2026-07-01"}, "before"},
		{"too long", []string{"--since", "2024-01-01", "--until", "2026-07-01"}, "366 days"},
		{"bad week", []string{"--week", "nope"}, "invalid week"},
		{"week with date", []string{"--week", "2026-W29", "--date", "2026-07-14"}, "--week"},
		{"week with since", []string{"--week", "2026-W29", "--since", "2026-07-14"}, "--week"},
		{"week with until", []string{"--week", "2026-W29", "--until", "2026-07-14"}, "--week"},
		{"totals without range", []string{"--totals"}, "--totals needs"},
		{"totals with date", []string{"--date", "2026-07-14", "--totals"}, "--totals needs"},
		{"skip-empty without range", []string{"--skip-empty"}, "--skip-empty needs"},
		{"skip-empty with date", []string{"--date", "2026-07-14", "--skip-empty"}, "--skip-empty needs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, _ := execute(t, failingSetup(apperr.New(apperr.KindSecretsLocked, "must not be called")),
				append([]string{"day", "--json"}, tt.args...)...)
			var env output.ErrorEnvelope
			if err := json.Unmarshal(out, &env); err != nil {
				t.Fatalf("exit %d: %v\n%s", code, err, out)
			}
			if env.Error.Kind != apperr.KindValidation || !strings.Contains(env.Error.Message, tt.want) {
				t.Errorf("error = %+v, want validation containing %q", env.Error, tt.want)
			}
		})
	}
}

func TestDay_LongestRangeIsAccepted(t *testing.T) {
	code, out, _ := execute(t, fakeSetup(&odootest.Fake{}), "day", "--since", "2024-01-01", "--until", "2024-12-31", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if n := outputtest.AssertList(t, output.SchemaDay, out); n != 366 {
		t.Errorf("got %d days, want 366", n)
	}
}

func TestDay_Table(t *testing.T) {
	fake := populated()
	overnight := day.Add(25 * time.Hour)
	fake.Attendances = append(fake.Attendances, odoo.AttendanceRecord{ID: 22, CheckIn: day.Add(22 * time.Hour), CheckOut: &overnight, WorkedHours: 3})
	code, out, stderr := execute(t, fakeSetup(fake), "day", "--since", "2026-07-14", "--until", "2026-07-16")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	want := `Tuesday 2026-07-14

Attendance:
  Check In         Check Out        Duration
  08:00            12:00            4:00
  22:00            2026-07-15 01:00 3:00

Timesheets:
  1:30  A very long project name that used to shift the table columns / Review
        1:30  #11  code review

Attended:    7:00
Booked:      1:30
Unbooked:    5:30

Wednesday 2026-07-15

Attendance: none

Timesheets:
  0:15  Internal
        0:15  #12  no task

Attended:    0:00
Booked:      0:15
Overbooked:  0:15

Thursday 2026-07-16

Attendance: none

Timesheets: none

Attended:    0:00
Booked:      0:00
Unbooked:    0:00
`
	if string(out) != want {
		t.Errorf("table output:\n%s\nwant:\n%s", out, want)
	}
}

func TestDay_RunningPeriod(t *testing.T) {
	in := time.Now().Add(-90 * time.Minute)
	fake := &odootest.Fake{Attendances: []odoo.AttendanceRecord{{ID: 1, CheckIn: in}}}
	date := in.Format("2006-01-02")
	code, out, stderr := execute(t, fakeSetup(fake), "day", "--date", date)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{"--:--", "1:30 (running)", "Attended:    1:30"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// TestDay_FakeBackend: the unbooked time of a day goes down by what is
// booked on it.
func TestDay_FakeBackend(t *testing.T) {
	useFakeBackend(t)
	setup := noSetup(t)
	const date = "2026-01-07"

	runJSON(t, setup, 0, nil, "clock", "add", "--date", date, "--in", "08:00", "--out", "12:00", "--json")
	var before, after output.Day
	runJSON(t, setup, 0, &before, "day", "--date", date, "--json")
	runJSON(t, setup, 0, nil, "entries", "add", "--project-id", "1", "--task-id", "11", "--date", date, "--hours", "1:30", "--description", "x", "--json")
	runJSON(t, setup, 0, &after, "day", "--date", date, "--json")

	if before.UnbookedMinutes != 240 || after.UnbookedMinutes != 150 || after.BookedMinutes != 90 {
		t.Errorf("unbooked %d → %d, booked %d", before.UnbookedMinutes, after.UnbookedMinutes, after.BookedMinutes)
	}
}

// TestDay_RunningPeriodJSON: the running period counts until now, like the
// totals.
func TestDay_RunningPeriodJSON(t *testing.T) {
	in := time.Now().Add(-90 * time.Minute)
	fake := &odootest.Fake{Attendances: []odoo.AttendanceRecord{{ID: 1, CheckIn: in}}}
	code, out, stderr := execute(t, fakeSetup(fake), "day", "--date", in.Format("2006-01-02"), "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	outputtest.AssertObject(t, output.SchemaDay, out)
	var got output.Day
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	p := got.Periods[0]
	if !p.Running || p.CheckOut != nil || p.WorkedMinutes != 90 || p.WorkedHours != got.AttendedHours {
		t.Errorf("period %+v, attended %v", p, got.AttendedHours)
	}
}

func TestDay_OverbookedJSON(t *testing.T) {
	// 2026-07-14 has 4:00 attended and 1:30 booked, 07-15 only 0:15 booked.
	var days []output.Day
	runJSON(t, fakeSetup(populated()), 0, &days, "day", "--since", "2026-07-14", "--until", "2026-07-15", "--json")
	if days[0].Overbooked || !days[1].Overbooked || days[1].UnbookedHours != -0.25 || days[1].UnbookedMinutes != -15 {
		t.Errorf("days = %+v", days)
	}
	_, out, _ := execute(t, fakeSetup(populated()), "day", "--date", "2026-07-14", "--json")
	if !strings.Contains(string(out), `"overbooked": false`) {
		t.Errorf("overbooked must always be present:\n%s", out)
	}
}

// dates returns the dates of days, space separated.
func dates(days []output.Day) string {
	var out []string
	for _, d := range days {
		out = append(out, d.Date)
	}
	return strings.Join(out, " ")
}

func TestDay_WeekAndSkipEmpty(t *testing.T) {
	// 2026-W29 is 07-13 to 07-19; populated() has data on 07-14 and 07-15.
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "week is Monday to Sunday", args: []string{"--week", "2026-W29"},
			want: "2026-07-13 2026-07-14 2026-07-15 2026-07-16 2026-07-17 2026-07-18 2026-07-19"},
		{name: "skip-empty week", args: []string{"--week", "2026-W29", "--skip-empty"}, want: "2026-07-14 2026-07-15"},
		{name: "skip-empty range", args: []string{"--since", "2026-07-15", "--until", "2026-07-17", "--skip-empty"}, want: "2026-07-15"},
		{name: "everything skipped is an empty array", args: []string{"--week", "2026-W02", "--skip-empty"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, stderr := execute(t, fakeSetup(populated()), append([]string{"day", "--json"}, tt.args...)...)
			if code != 0 {
				t.Fatalf("exit %d: %s %s", code, out, stderr)
			}
			outputtest.AssertList(t, output.SchemaDay, out)
			var got []output.Day
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			if dates(got) != tt.want {
				t.Errorf("dates = %q, want %q", dates(got), tt.want)
			}
		})
	}
}

func TestDay_Totals(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		days  string
		total output.DayTotals
	}{
		{
			name: "range", args: []string{"--since", "2026-07-14", "--until", "2026-07-15"},
			days: "2026-07-14 2026-07-15",
			total: output.DayTotals{AttendedHours: 4, AttendedMinutes: 240, BookedHours: 1.75, BookedMinutes: 105,
				UnbookedHours: 2.25, UnbookedMinutes: 135},
		},
		{
			name: "skipped days do not change the total", args: []string{"--week", "2026-W29", "--skip-empty"},
			days: "2026-07-14 2026-07-15",
			total: output.DayTotals{AttendedHours: 4, AttendedMinutes: 240, BookedHours: 1.75, BookedMinutes: 105,
				UnbookedHours: 2.25, UnbookedMinutes: 135},
		},
		{
			name: "overbooked total", args: []string{"--since", "2026-07-15", "--until", "2026-07-15"},
			days: "2026-07-15",
			total: output.DayTotals{BookedHours: 0.25, BookedMinutes: 15,
				UnbookedHours: -0.25, UnbookedMinutes: -15, Overbooked: true},
		},
		{name: "nothing left", args: []string{"--week", "2026-W02", "--skip-empty"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, stderr := execute(t, fakeSetup(populated()), append([]string{"day", "--totals", "--json"}, tt.args...)...)
			if code != 0 {
				t.Fatalf("exit %d: %s %s", code, out, stderr)
			}
			outputtest.AssertObject(t, output.SchemaDayTotals, out)
			var got output.DayRange
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			if dates(got.Days) != tt.days || got.Days == nil {
				t.Errorf("days = %q (%v), want %q", dates(got.Days), got.Days == nil, tt.days)
			}
			if got.Total != tt.total {
				t.Errorf("total = %+v, want %+v", got.Total, tt.total)
			}
		})
	}
}

func TestDay_TableTotalsAndSkipEmpty(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string // in this order
		not  []string
	}{
		{
			name: "total block after the days",
			args: []string{"--week", "2026-W29", "--skip-empty", "--totals"},
			want: []string{"Tuesday 2026-07-14", "Wednesday 2026-07-15",
				"\n\nTotal 2026-07-13 to 2026-07-19\n\nAttended:    4:00\nBooked:      1:45\nUnbooked:    2:15\n"},
			not: []string{"Monday 2026-07-13", "Thursday"},
		},
		{
			name: "overbooked total",
			args: []string{"--since", "2026-07-15", "--until", "2026-07-15", "--totals"},
			want: []string{"Total 2026-07-15 to 2026-07-15\n\nAttended:    0:00\nBooked:      0:15\nOverbooked:  0:15\n"},
			not:  []string{"Unbooked"},
		},
		{
			name: "everything skipped says so",
			args: []string{"--week", "2026-W02", "--skip-empty"},
			want: []string{"No days with attendance or entries.\n"},
			not:  []string{"Total", "Attended"},
		},
		{
			name: "everything skipped keeps the total",
			args: []string{"--week", "2026-W02", "--skip-empty", "--totals"},
			want: []string{"No days with attendance or entries.\n\nTotal 2026-01-05 to 2026-01-11\n"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, stderr := execute(t, fakeSetup(populated()), append([]string{"day"}, tt.args...)...)
			if code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			rest := string(out)
			for _, w := range tt.want {
				i := strings.Index(rest, w)
				if i < 0 {
					t.Fatalf("output lacks %q (in order):\n%s", w, out)
				}
				rest = rest[i+len(w):]
			}
			for _, n := range tt.not {
				if strings.Contains(string(out), n) {
					t.Errorf("output contains %q:\n%s", n, out)
				}
			}
		})
	}
}
