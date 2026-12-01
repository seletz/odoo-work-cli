package config

import (
	"fmt"
	"strings"
)

// AttendanceConfig is the [attendance] table: it pins the hr.employee
// record attendance commands act on (#134). A user has one employee per
// company; by default the CLI uses the one of the user's current company
// (res.users.employee_id), which is the one Odoo's attendance button acts
// on. Set EmployeeID, or Company to choose the linked employee of that
// company, when the attendance is kept on another one. Setting both is an
// error.
type AttendanceConfig struct {
	EmployeeID int64  `toml:"employee_id"`
	Company    string `toml:"company"`
}

// Pinned reports whether an employee is pinned.
//
// :returns: true when employee_id or company is set
func (a AttendanceConfig) Pinned() bool {
	return a.EmployeeID != 0 || a.Company != ""
}

// Check validates the table.
//
// :returns: nil, or an error naming [attendance]
func (a AttendanceConfig) Check() error {
	switch {
	case a.EmployeeID < 0:
		return fmt.Errorf("[attendance] employee_id must be a positive employee ID, got %d", a.EmployeeID)
	case a.Company != "" && strings.TrimSpace(a.Company) == "":
		return fmt.Errorf("[attendance] company must not be blank")
	case a.EmployeeID != 0 && a.Company != "":
		return fmt.Errorf("[attendance] sets both employee_id and company: set only one")
	}
	return nil
}

// ForAttendance adapts the needs of a command to the [attendance] pin.
// Clocking in or out without --at uses the web session only when the
// pinned employee is the one of the web session; otherwise it writes the
// record over XML-RPC. Which case applies is known only after connecting,
// so with a pin the web secrets are resolved when configured but not
// required (NeedWebOptional); the client reports a missing web password
// only when it takes the web toggle path.
//
// :param a: the [attendance] table
// :returns: the needs to resolve and check
func (n Needs) ForAttendance(a AttendanceConfig) Needs {
	if !a.Pinned() || n&NeedWeb == 0 {
		return n
	}
	return n&^NeedWeb | NeedWebOptional
}
