package odoo

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/config"
	goOdoo "github.com/skilld-labs/go-odoo"
)

// odooDatetimeFormat is the datetime format used by Odoo XML-RPC.
const odooDatetimeFormat = "2006-01-02 15:04:05"

// SetAttendance pins the employee attendance commands act on, from the
// [attendance] table of the config (#134). The zero value keeps the
// default: res.users.employee_id, see findEmployeeID.
//
// :param a: the [attendance] table
func (x *XMLRPCClient) SetAttendance(a config.AttendanceConfig) {
	x.attendance = a
	x.pinned = nil
}

// findEmployeeID returns the hr.employee the authenticated user's attendance
// belongs to. With [attendance] set, that is the pinned employee (#134).
// Otherwise it is the one Odoo's systray controller acts on
// (res.users.employee_id, the employee of the user's current company); only
// when that is empty, the first employee linked to the login is used. A
// user can have an employee per company, so the two can differ (#119).
func (x *XMLRPCClient) findEmployeeID() (int64, error) {
	if x.attendance.Pinned() {
		e, err := x.pinnedEmployee()
		return e.ID, err
	}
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

// pinnedEmployee resolves the [attendance] pin among the employees linked
// to the login. The result is kept: the link does not change while the
// client lives.
//
// :returns: the pinned employee, or a config error when it is not linked
func (x *XMLRPCClient) pinnedEmployee() (UserEmployee, error) {
	if x.pinned != nil {
		return *x.pinned, nil
	}
	linked, err := x.linkedEmployees()
	if err != nil {
		return UserEmployee{}, err
	}
	e, err := matchPin(x.attendance, linked, x.login)
	if err != nil {
		return UserEmployee{}, err
	}
	x.pinned = &e
	return e, nil
}

// pinError is a pin that matches no linked employee, or several. It is a
// config error; whoami reports it as a warning.
type pinError struct{ error }

func (e pinError) Unwrap() error { return e.error }

// matchPin finds the employee the pin names: by ID, or by the name of its
// company (case-insensitive).
//
// :returns: the employee, or a pinError of kind config
func matchPin(pin config.AttendanceConfig, linked []UserEmployee, login string) (UserEmployee, error) {
	var matches []UserEmployee
	for _, e := range linked {
		if pin.EmployeeID != 0 && e.ID == pin.EmployeeID ||
			pin.EmployeeID == 0 && strings.EqualFold(strings.TrimSpace(e.Company), strings.TrimSpace(pin.Company)) {
			matches = append(matches, e)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return UserEmployee{}, pinError{apperr.New(apperr.KindConfig,
			"[attendance] %s is not an employee of user %q; the user's employees are: %s",
			pinSetting(pin), login, describeEmployees(linked))}
	default:
		return UserEmployee{}, pinError{apperr.New(apperr.KindConfig,
			"[attendance] %s matches %d employees (%s): set employee_id instead",
			pinSetting(pin), len(matches), describeEmployees(matches))}
	}
}

// pinSetting renders the pin as it is written in the config.
func pinSetting(pin config.AttendanceConfig) string {
	if pin.EmployeeID != 0 {
		return fmt.Sprintf("employee_id = %d", pin.EmployeeID)
	}
	return fmt.Sprintf("company = %q", pin.Company)
}

// describeEmployees lists employees as "#ID name, company".
func describeEmployees(employees []UserEmployee) string {
	if len(employees) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(employees))
	for _, e := range employees {
		parts = append(parts, e.describe())
	}
	return strings.Join(parts, "; ")
}

// describe renders the employee as "#ID name, company".
func (e UserEmployee) describe() string {
	s := fmt.Sprintf("#%d %s", e.ID, e.Name)
	if e.Company != "" {
		s += ", " + e.Company
	}
	return s
}

// clockDirect reports whether clock in/out must write the record over
// XML-RPC instead of toggling it through the web session: an employee is
// pinned and it is not the one the web controller acts on, so the toggle
// would change the attendance of the other employee (#134).
func (x *XMLRPCClient) clockDirect() (bool, error) {
	if !x.attendance.Pinned() {
		return false, nil
	}
	pinned, err := x.pinnedEmployee()
	if err != nil {
		return false, err
	}
	web, err := x.currentCompanyEmployee()
	if err != nil {
		return false, err
	}
	return web.ID != pinned.ID, nil
}

// userEmployees lists the employee records of the user and marks the one
// findEmployeeID resolves (Used, and Pinned with [attendance]) and the one
// the web controller acts on. A pin that matches no employee is returned
// as a pinError together with the list.
func (x *XMLRPCClient) userEmployees() ([]UserEmployee, error) {
	current, err := x.currentCompanyEmployee()
	if err != nil {
		return nil, err
	}
	employees, err := x.linkedEmployees()
	if err != nil {
		return nil, err
	}
	if current.ID != 0 {
		i := slices.IndexFunc(employees, func(e UserEmployee) bool { return e.ID == current.ID })
		if i < 0 {
			employees = append(employees, current)
			i = len(employees) - 1
		}
		employees[i].WebController = true
	}
	used := -1
	switch {
	case x.attendance.Pinned():
		pinned, err := matchPin(x.attendance, employees, x.login)
		if err != nil {
			return employees, err
		}
		used = slices.IndexFunc(employees, func(e UserEmployee) bool { return e.ID == pinned.ID })
		employees[used].Pinned = true
	case current.ID != 0:
		used = slices.IndexFunc(employees, func(e UserEmployee) bool { return e.WebController })
	case len(employees) > 0:
		used = 0
	}
	if used >= 0 {
		employees[used].Used = true
	}
	return employees, nil
}

// fillLastAttendance reads the newest attendance record of each employee:
// one search_read per employee, limited to one record. An employee whose
// records cannot be read is left without one.
func (x *XMLRPCClient) fillLastAttendance(employees []UserEmployee) {
	for i := range employees {
		criteria := goOdoo.NewCriteria().Add("employee_id", "=", employees[i].ID)
		opts := goOdoo.NewOptions().
			FetchFields("id", "employee_id", "check_in", "check_out", "worked_hours").
			Limit(1).Add("order", "check_in desc")
		records, err := x.searchReadRaw("hr.attendance", criteria, opts)
		if err != nil || len(records) == 0 {
			continue
		}
		if rec, err := parseAttendanceRecord(records[0]); err == nil {
			employees[i].LastAttendance = rec
		}
	}
}

// AttendanceWarning reports, when no employee is pinned, another linked
// employee with more recent attendance than the one attendance commands
// use, and the [attendance] setting that pins it (#134). With a pin, or a
// single employee, there is nothing to report and nothing is read.
//
// :returns: the warning, or ""
func (x *XMLRPCClient) AttendanceWarning() (string, error) {
	if x.attendance.Pinned() {
		return "", nil
	}
	employees, err := x.userEmployees()
	if err != nil {
		return "", err
	}
	if len(employees) < 2 {
		return "", nil
	}
	x.fillLastAttendance(employees)
	return recentAttendanceWarning(employees), nil
}

// recentAttendanceWarning names the employee with the newest attendance
// when that is not the used one and nothing is pinned.
func recentAttendanceWarning(employees []UserEmployee) string {
	i := slices.IndexFunc(employees, func(e UserEmployee) bool { return e.Used })
	if i < 0 || employees[i].Pinned {
		return ""
	}
	used := employees[i]
	var newest *UserEmployee
	for j := range employees {
		e := &employees[j]
		if e.Used || e.LastAttendance == nil {
			continue
		}
		if used.LastAttendance != nil && !e.LastAttendance.CheckIn.After(used.LastAttendance.CheckIn) {
			continue
		}
		if newest == nil || e.LastAttendance.CheckIn.After(newest.LastAttendance.CheckIn) {
			newest = e
		}
	}
	if newest == nil {
		return ""
	}
	return fmt.Sprintf("employee %s has more recent attendance (check-in %s) than %s, which attendance commands use; "+
		"to use it, set [attendance] employee_id = %d in the config",
		newest.describe(), newest.LastAttendance.CheckIn.Local().Format("2006-01-02 15:04"),
		used.describe(), newest.ID)
}

// EmployeeWarning describes why attendance may not behave as expected: the
// employee records could not be read, the [attendance] pin matches none,
// the user has several, the one the CLI uses is not the one Odoo's
// attendance button acts on, or another one has more recent attendance.
// With a valid pin only a problem with the pin is reported.
//
// :returns: the warning, or "" when there is nothing to report
func (u UserInfo) EmployeeWarning() string {
	if u.EmployeeError != "" {
		return "could not read the employee records: " + u.EmployeeError
	}
	if u.PinError != "" {
		return u.PinError
	}
	var used UserEmployee
	for _, e := range u.Employees {
		if e.Used {
			used = e
		}
	}
	if used.Pinned {
		return ""
	}
	var warnings []string
	if used.ID != 0 && !used.WebController {
		warnings = append(warnings, fmt.Sprintf("res.users.employee_id is empty (no employee in your current company): Odoo's attendance button has no employee to act on, but attendance commands read ID %d", used.ID))
	}
	if len(u.Employees) > 1 {
		warnings = append(warnings, fmt.Sprintf("%d employee records are linked to this user: attendance commands use only ID %d (%s) and do not show records of the others", len(u.Employees), used.ID, used.Name))
	}
	if w := recentAttendanceWarning(u.Employees); w != "" {
		warnings = append(warnings, w)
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
// When the pinned employee is not the web controller's, it creates the
// record over XML-RPC at the current time instead (ClockInAt, #134).
// Returns the new attendance record ID. Returns an error if already clocked
// in, and a conflict error if no record is running after the toggle (#119).
func (x *XMLRPCClient) ClockIn() (int64, error) {
	direct, err := x.clockDirect()
	if err != nil {
		return 0, err
	}
	if direct {
		return x.ClockInAt(time.Now())
	}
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
// When the pinned employee is not the web controller's, it closes the
// record over XML-RPC at the current time instead (ClockOutAt, #134).
// Returns the completed record with worked_hours, or a conflict error if the
// record is still running after the toggle (#119).
func (x *XMLRPCClient) ClockOut() (*AttendanceRecord, error) {
	direct, err := x.clockDirect()
	if err != nil {
		return nil, err
	}
	if direct {
		return x.ClockOutAt(time.Now())
	}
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
