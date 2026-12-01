package odoo

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	goOdoo "github.com/skilld-labs/go-odoo"
)

// odooDatetimeFormat is the datetime format used by Odoo XML-RPC.
const odooDatetimeFormat = "2006-01-02 15:04:05"

// findEmployeeID returns the hr.employee the authenticated user's attendance
// belongs to: the one Odoo's systray controller acts on
// (res.users.employee_id, the employee of the user's current company). Only
// when that is empty, the first employee linked to the login is used. A user
// can have an employee per company, so the two can differ (#119).
func (x *XMLRPCClient) findEmployeeID() (int64, error) {
	current, err := x.currentCompanyEmployee()
	if err != nil {
		return 0, err
	}
	if current.ID != 0 {
		return current.ID, nil
	}

	linked, err := x.linkedEmployees()
	if err != nil {
		return 0, err
	}
	if len(linked) == 0 {
		return 0, apperr.New(apperr.KindNotFound, "no employee record found for user %q", x.login)
	}
	return linked[0].ID, nil
}

// userEmployees lists the employee records of the user and marks the one
// findEmployeeID resolves and the one the web controller acts on.
func (x *XMLRPCClient) userEmployees() ([]UserEmployee, error) {
	current, err := x.currentCompanyEmployee()
	if err != nil {
		return nil, err
	}
	employees, err := x.linkedEmployees()
	if err != nil {
		return nil, err
	}
	if current.ID == 0 {
		if len(employees) > 0 {
			employees[0].Used = true
		}
		return employees, nil
	}
	i := slices.IndexFunc(employees, func(e UserEmployee) bool { return e.ID == current.ID })
	if i < 0 {
		employees = append(employees, current)
		i = len(employees) - 1
	}
	employees[i].Used, employees[i].WebController = true, true
	return employees, nil
}

// EmployeeWarning describes why attendance may not behave as expected: the
// employee records could not be read, the user has several, or the one the
// CLI uses is not the one Odoo's attendance button acts on.
//
// :returns: the warning, or "" when there is nothing to report
func (u UserInfo) EmployeeWarning() string {
	if u.EmployeeError != "" {
		return "could not read the employee records: " + u.EmployeeError
	}
	var used UserEmployee
	for _, e := range u.Employees {
		if e.Used {
			used = e
		}
	}
	var warnings []string
	if used.ID != 0 && !used.WebController {
		warnings = append(warnings, fmt.Sprintf("res.users.employee_id is empty (no employee in your current company): Odoo's attendance button has no employee to act on, but attendance commands read ID %d", used.ID))
	}
	if len(u.Employees) > 1 {
		warnings = append(warnings, fmt.Sprintf("%d employee records are linked to this user: attendance commands use only ID %d (%s) and do not show records of the others", len(u.Employees), used.ID, used.Name))
	}
	return strings.Join(warnings, "; ")
}

// currentCompanyEmployee reads res.users.employee_id of the user, which Odoo
// computes for the user's current company. Only that field is requested, see
// WhoAmI.
//
// :returns: ID and name of the employee, the zero value when there is none
func (x *XMLRPCClient) currentCompanyEmployee() (UserEmployee, error) {
	criteria := goOdoo.NewCriteria().Add("login", "=", x.login)
	opts := goOdoo.NewOptions().FetchFields("employee_id").Limit(1)
	records, err := x.searchReadRaw("res.users", criteria, opts)
	if err != nil && !IsNotFound(err) {
		return UserEmployee{}, fmt.Errorf("looking up the user's employee: %w", err)
	}
	if len(records) == 0 {
		return UserEmployee{}, nil
	}
	v := records[0]["employee_id"]
	return UserEmployee{ID: extractMany2OneID(v), Name: extractMany2OneName(v)}, nil
}

// linkedEmployees returns the hr.employee records of the login that the API
// user can see, in Odoo's default order.
func (x *XMLRPCClient) linkedEmployees() ([]UserEmployee, error) {
	criteria := goOdoo.NewCriteria().Add("user_id.login", "=", x.login)
	opts := goOdoo.NewOptions().FetchFields("id", "name", "company_id")

	records, err := x.searchReadRaw("hr.employee", criteria, opts)
	if err != nil && !IsNotFound(err) {
		return nil, fmt.Errorf("looking up employee: %w", err)
	}

	employees := make([]UserEmployee, 0, len(records))
	for _, r := range records {
		e := UserEmployee{Company: extractMany2OneName(r["company_id"])}
		switch id := r["id"].(type) {
		case int64:
			e.ID = id
		case float64:
			e.ID = int64(id)
		default:
			return nil, fmt.Errorf("unexpected employee id type %T", r["id"])
		}
		e.Name, _ = r["name"].(string)
		employees = append(employees, e)
	}
	return employees, nil
}

// toggleNoEffectHint tells what to do after a toggle without effect. The
// toggle is not specific to a record: it acts on the employee the web session
// resolves, so it may have changed something else and must not be retried
// blindly.
const toggleNoEffectHint = "check the attendance in Odoo before retrying " +
	"(whoami lists your employee records), or use --at, " +
	"which writes the record directly"

// attendanceToggle calls the Odoo systray attendance toggle via JSON-RPC.
// This controller endpoint internally uses sudo() to bypass hr.attendance
// ACLs, so it works for non-admin users. Requires an authenticated web
// session (WebPassword), since Odoo rejects API keys for session auth.
func (x *XMLRPCClient) attendanceToggle() error {
	session, err := x.jsonSession()
	if err != nil {
		return err
	}
	_, err = session.call("/hr_attendance/systray_check_in_out", map[string]interface{}{})
	if err != nil {
		return fmt.Errorf("toggling attendance: %w", err)
	}
	return nil
}

// ClockIn toggles attendance state to clocked-in via the Odoo web controller.
// Returns the new attendance record ID. Returns an error if already clocked
// in, and a conflict error if no record is running after the toggle (#119).
func (x *XMLRPCClient) ClockIn() (int64, error) {
	if err := x.requireWebPassword(); err != nil {
		return 0, err
	}
	empID, err := x.findEmployeeID()
	if err != nil {
		return 0, err
	}
	status, err := fetchAttendanceStatus(x.searchReadRaw, empID, time.Now())
	if err != nil {
		return 0, err
	}
	if status.ClockedIn {
		return 0, apperr.New(apperr.KindConflict, "already clocked in")
	}

	if err := x.attendanceToggle(); err != nil {
		return 0, err
	}

	// Re-read the same employee to get the new record ID.
	updated, err := fetchAttendanceStatus(x.searchReadRaw, empID, time.Now())
	if err != nil {
		return 0, fmt.Errorf("reading status after clock in: %w", err)
	}
	if !updated.ClockedIn {
		return 0, apperr.New(apperr.KindConflict, "clock in did not take effect: no attendance record is running after the Odoo web session toggled attendance; %s", toggleNoEffectHint)
	}
	return updated.CurrentID, nil
}

// ClockOut toggles attendance state to clocked-out via the Odoo web controller.
// Returns the completed record with worked_hours, or a conflict error if the
// record is still running after the toggle (#119).
func (x *XMLRPCClient) ClockOut() (*AttendanceRecord, error) {
	if err := x.requireWebPassword(); err != nil {
		return nil, err
	}
	status, err := x.AttendanceStatus()
	if err != nil {
		return nil, err
	}
	if !status.ClockedIn {
		return nil, apperr.New(apperr.KindConflict, "not clocked in")
	}

	recordID := status.CurrentID

	if err := x.attendanceToggle(); err != nil {
		return nil, err
	}

	// Re-read the closed record to get computed worked_hours.
	criteria := goOdoo.NewCriteria().Add("id", "=", recordID)
	opts := goOdoo.NewOptions().
		FetchFields("id", "employee_id", "check_in", "check_out", "worked_hours")
	records, err := x.searchReadRaw("hr.attendance", criteria, opts)
	if err != nil {
		return nil, fmt.Errorf("re-reading attendance record: %w", err)
	}
	if len(records) == 0 {
		return nil, apperr.New(apperr.KindNotFound, "attendance record %d not found after update", recordID)
	}

	rec, err := parseAttendanceRecord(records[0])
	if err != nil {
		return nil, err
	}
	if rec.CheckOut == nil {
		return nil, apperr.New(apperr.KindConflict, "clock out did not take effect: attendance record %d is still running (no check_out) after the Odoo web session toggled attendance; %s", recordID, toggleNoEffectHint)
	}
	return rec, nil
}

// attendanceSearchFunc abstracts over searchReadRaw for testing.
type attendanceSearchFunc func(model string, criteria *goOdoo.Criteria, opts *goOdoo.Options) ([]map[string]interface{}, error)

// AttendanceStatus returns the current clock state and today's attendance periods.
func (x *XMLRPCClient) AttendanceStatus() (*AttendanceStatus, error) {
	empID, err := x.findEmployeeID()
	if err != nil {
		return nil, err
	}
	return fetchAttendanceStatus(x.searchReadRaw, empID, time.Now())
}

// fetchAttendanceStatus queries attendance records and builds the status.
// It fetches both today's records (by check_in date) and any open records
// from previous days (check_out = false), so that overnight attendance
// spanning midnight is correctly detected.
func fetchAttendanceStatus(searchFn attendanceSearchFunc, empID int64, now time.Time) (*AttendanceStatus, error) {
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	tomorrowStart := todayStart.AddDate(0, 0, 1)

	all, err := fetchAttendanceRange(searchFn, empID, todayStart, tomorrowStart)
	if err != nil {
		return nil, err
	}

	return buildAttendanceStatus(all, now)
}

// fetchAttendanceRange queries raw attendance records for [from, to).
// It fetches records checked in within the range plus any still-open
// records that started before the range (check_out = false), so that
// attendance spanning midnight is correctly included.
func fetchAttendanceRange(searchFn attendanceSearchFunc, empID int64, from, to time.Time) ([]map[string]interface{}, error) {
	// Odoo compares datetimes as UTC strings; normalize the bounds so that
	// callers may pass local times.
	from = from.UTC()
	to = to.UTC()

	opts := goOdoo.NewOptions().
		FetchFields("id", "employee_id", "check_in", "check_out", "worked_hours")

	// Query 1: records checked in within the range.
	rangeCriteria := goOdoo.NewCriteria().
		Add("employee_id", "=", empID).
		Add("check_in", ">=", from.Format(odooDatetimeFormat)).
		Add("check_in", "<", to.Format(odooDatetimeFormat))

	records, err := searchFn("hr.attendance", rangeCriteria, opts)
	if IsNotFound(err) {
		records = nil
	} else if err != nil {
		return nil, fmt.Errorf("fetching attendance: %w", err)
	}

	// Query 2: open records from before the range (check_in before from,
	// check_out = false). This catches overnight attendance that started
	// before midnight.
	openCriteria := goOdoo.NewCriteria().
		Add("employee_id", "=", empID).
		Add("check_in", "<", from.Format(odooDatetimeFormat)).
		Add("check_out", "=", false)

	openRecords, err := searchFn("hr.attendance", openCriteria, opts)
	if IsNotFound(err) {
		openRecords = nil
	} else if err != nil {
		return nil, fmt.Errorf("fetching open attendance: %w", err)
	}

	// Merge: open records first, then in-range records.
	return append(openRecords, records...), nil
}

// listAttendanceRecords fetches and parses attendance records for [from, to).
func listAttendanceRecords(searchFn attendanceSearchFunc, empID int64, from, to time.Time) ([]AttendanceRecord, error) {
	raw, err := fetchAttendanceRange(searchFn, empID, from, to)
	if err != nil {
		return nil, err
	}

	records := make([]AttendanceRecord, 0, len(raw))
	for _, r := range raw {
		rec, err := parseAttendanceRecord(r)
		if err != nil {
			return nil, err
		}
		records = append(records, *rec)
	}
	return records, nil
}

// ListAttendance returns the current employee's attendance records with
// check_in in [from, to), plus any still-open records that started before
// the range (midnight wrap).
func (x *XMLRPCClient) ListAttendance(from, to time.Time) ([]AttendanceRecord, error) {
	empID, err := x.findEmployeeID()
	if err != nil {
		return nil, err
	}
	return listAttendanceRecords(x.searchReadRaw, empID, from, to)
}

// SumAttendanceHours totals worked hours across attendance records.
// Closed records contribute their WorkedHours; open records contribute
// the elapsed time from check-in until now.
func SumAttendanceHours(records []AttendanceRecord, now time.Time) float64 {
	var total float64
	for _, r := range records {
		if r.CheckOut == nil {
			total += now.Sub(r.CheckIn).Hours()
		} else {
			total += r.WorkedHours
		}
	}
	return total
}

// buildAttendanceStatus processes raw Odoo attendance records into an
// AttendanceStatus summary. The now parameter is used to compute elapsed
// time for open (running) periods.
func buildAttendanceStatus(records []map[string]interface{}, now time.Time) (*AttendanceStatus, error) {
	status := &AttendanceStatus{}
	for _, r := range records {
		rec, err := parseAttendanceRecord(r)
		if err != nil {
			return nil, err
		}
		status.Periods = append(status.Periods, *rec)

		if rec.CheckOut == nil {
			status.ClockedIn = true
			status.CurrentID = rec.ID
			checkIn := rec.CheckIn
			status.CheckIn = &checkIn
			// For running period, compute elapsed time.
			elapsed := now.Sub(rec.CheckIn).Hours()
			status.TotalHours += elapsed
		} else {
			status.TotalHours += rec.WorkedHours
		}
	}

	return status, nil
}

// parseAttendanceRecord converts a raw Odoo record map to an AttendanceRecord.
func parseAttendanceRecord(r map[string]interface{}) (*AttendanceRecord, error) {
	rec := &AttendanceRecord{
		Employee: extractMany2OneName(r["employee_id"]),
	}

	switch id := r["id"].(type) {
	case int64:
		rec.ID = id
	case float64:
		rec.ID = int64(id)
	}

	rec.EmployeeID = extractMany2OneID(r["employee_id"])

	if checkIn, ok := r["check_in"].(string); ok {
		t, err := time.Parse(odooDatetimeFormat, checkIn)
		if err != nil {
			return nil, fmt.Errorf("parsing check_in %q: %w", checkIn, err)
		}
		rec.CheckIn = t
	}

	if co := r["check_out"]; co != nil && co != false {
		if checkOut, ok := co.(string); ok {
			t, err := time.Parse(odooDatetimeFormat, checkOut)
			if err != nil {
				return nil, fmt.Errorf("parsing check_out %q: %w", checkOut, err)
			}
			rec.CheckOut = &t
		}
	}

	if wh, ok := r["worked_hours"].(float64); ok {
		rec.WorkedHours = wh
	}

	return rec, nil
}
