package odoo

import (
	"fmt"
	"time"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	goOdoo "github.com/skilld-labs/go-odoo"
)

// odooDatetimeFormat is the datetime format used by Odoo XML-RPC.
const odooDatetimeFormat = "2006-01-02 15:04:05"

// findEmployeeID looks up the hr.employee ID for the authenticated user.
func (x *XMLRPCClient) findEmployeeID() (int64, error) {
	criteria := goOdoo.NewCriteria().Add("user_id.login", "=", x.login)
	opts := goOdoo.NewOptions().FetchFields("id")

	records, err := x.searchReadRaw("hr.employee", criteria, opts)
	if err != nil {
		return 0, fmt.Errorf("looking up employee: %w", err)
	}
	if len(records) == 0 {
		return 0, apperr.New(apperr.KindNotFound, "no employee record found for user %q", x.login)
	}

	r := records[0]
	switch id := r["id"].(type) {
	case int64:
		return id, nil
	case float64:
		return int64(id), nil
	default:
		return 0, fmt.Errorf("unexpected employee id type %T", r["id"])
	}
}

// toggleNoEffectHint tells what to do after a toggle without effect. The
// toggle is not specific to a record: it acts on the employee the web session
// resolves, so it may have changed something else and must not be retried
// blindly.
const toggleNoEffectHint = "check the attendance in Odoo before retrying " +
	"(the web session may act for another of your employees), or use --at, " +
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
	status, err := x.AttendanceStatus()
	if err != nil {
		return 0, err
	}
	if status.ClockedIn {
		return 0, apperr.New(apperr.KindConflict, "already clocked in")
	}

	if err := x.attendanceToggle(); err != nil {
		return 0, err
	}

	// Re-read to get the new record ID.
	updated, err := x.AttendanceStatus()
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
