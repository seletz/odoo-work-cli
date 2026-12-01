package odoo

import "time"

// UserEmployee is an hr.employee record linked to the user.
type UserEmployee struct {
	ID      int64
	Name    string
	Company string
	// Used marks the record attendance commands act on.
	Used bool
	// WebController marks res.users.employee_id, the record Odoo's
	// attendance button (the systray controller) acts on.
	WebController bool
	// Pinned marks the record [attendance] in the config pins (#134).
	Pinned bool
	// LastAttendance is the newest attendance record of the employee
	// (whoami), nil when there is none or it could not be read.
	LastAttendance *AttendanceRecord
}

// UserInfo holds identity information for the current Odoo user.
type UserInfo struct {
	ID      int64
	Name    string
	Login   string
	Email   string
	Company string
	// Employees are the hr.employee records linked to the user.
	Employees []UserEmployee `json:"-"`
	// EmployeeError says why Employees could not be read.
	EmployeeError string `json:"-"`
	// PinError says why the [attendance] pin matches no employee.
	PinError string `json:"-"`
}

// ProjectInfo holds summary information for an Odoo project.
type ProjectInfo struct {
	ID             int64
	Name           string
	Active         bool
	Customer       string
	Company        string
	CompanyID      int64
	Stage          string
	ProjectManager string
	ExtraFields    map[string]string
}

// TaskInfo holds summary information for an Odoo task.
type TaskInfo struct {
	ID        int64
	Name      string
	Project   string
	ProjectID int64
	Company   string
	CompanyID int64
	Stage     string
	Active    bool
}

// TimesheetEntry holds a single timesheet line from Odoo.
type TimesheetEntry struct {
	ID              int64
	Date            string
	ProjectID       int64
	Project         string
	TaskID          int64
	Task            string
	Name            string
	Hours           float64
	Employee        string
	ValidatedStatus string
	Company         string
}

// TimesheetWriteParams holds parameters for creating or updating a timesheet entry.
type TimesheetWriteParams struct {
	// ProjectID is the Odoo ID of the project (required for create).
	ProjectID int64
	// TaskID is the Odoo ID of the task (optional, 0 means no task).
	TaskID int64
	// Date is the entry date in "YYYY-MM-DD" format (required for create).
	Date string
	// Name is the description of work done (required for create).
	Name string
	// Hours is the number of hours logged (required for create, must be > 0).
	Hours float64
}

// FieldInfo holds metadata about a single model field.
type FieldInfo struct {
	Name     string
	Type     string
	String   string
	Required bool
}

// AttendanceRecord holds a single attendance period from Odoo.
type AttendanceRecord struct {
	ID          int64
	EmployeeID  int64
	Employee    string
	CheckIn     time.Time
	CheckOut    *time.Time // nil if still clocked in
	WorkedHours float64
}

// AttendanceStatus holds the current clock-in/out state and today's periods.
type AttendanceStatus struct {
	ClockedIn  bool
	CurrentID  int64              // open record ID (0 if not clocked in)
	CheckIn    *time.Time         // current period start
	Periods    []AttendanceRecord // all today's records
	TotalHours float64
}

// Client defines the interface for interacting with an Odoo instance.
type Client interface {
	// Close releases underlying client resources.
	Close()
	// WhoAmI returns the identity of the currently authenticated user.
	WhoAmI() (*UserInfo, error)
	// ListProjects returns projects from Odoo, applying configured filters.
	ListProjects() ([]ProjectInfo, error)
	// SearchProjects returns projects whose name or customer contains text
	// (case-insensitive, matched by Odoo), applying configured filters.
	SearchProjects(text string) ([]ProjectInfo, error)
	// ListAllProjects returns all projects from Odoo, ignoring configured filters.
	ListAllProjects() ([]ProjectInfo, error)
	// ListTasks returns tasks, optionally filtered by project ID, applying configured filters.
	ListTasks(projectID int64) ([]TaskInfo, error)
	// SearchTasks returns tasks whose name contains text (case-insensitive,
	// matched by Odoo), optionally filtered by project ID, applying
	// configured filters.
	SearchTasks(projectID int64, text string) ([]TaskInfo, error)
	// ListAllTasks returns tasks ignoring configured filters, optionally filtered by project ID.
	ListAllTasks(projectID int64) ([]TaskInfo, error)
	// ListTimesheets returns timesheet entries for the given date range,
	// applying configured filters.
	ListTimesheets(dateFrom, dateTo string) ([]TimesheetEntry, error)
	// ListAllTimesheets returns timesheet entries for the given date range,
	// ignoring configured filters.
	ListAllTimesheets(dateFrom, dateTo string) ([]TimesheetEntry, error)
	// GetTimesheet returns a single timesheet entry by ID.
	GetTimesheet(id int64) (*TimesheetEntry, error)
	// GetFields returns field metadata for the given Odoo model.
	GetFields(model string) ([]FieldInfo, error)
	// CreateTimesheet creates a new timesheet entry and returns its ID.
	CreateTimesheet(params TimesheetWriteParams) (int64, error)
	// UpdateTimesheet partially updates an existing timesheet entry.
	// Only the fields present in the map are updated.
	UpdateTimesheet(id int64, fields map[string]interface{}) error
	// DeleteTimesheet deletes a timesheet entry by ID.
	DeleteTimesheet(id int64) error
	// ClockIn creates an attendance record with check_in = now.
	ClockIn() (int64, error)
	// ClockOut writes check_out = now on the open attendance record.
	ClockOut() (*AttendanceRecord, error)
	// ClockInAt creates an attendance record with an explicit check-in time
	// via XML-RPC. Requires attendance officer rights.
	ClockInAt(checkIn time.Time) (int64, error)
	// ClockOutAt closes the open attendance record at an explicit time via
	// XML-RPC. Requires attendance officer rights.
	ClockOutAt(checkOut time.Time) (*AttendanceRecord, error)
	// CreateAttendance creates a closed attendance record with explicit
	// check-in and check-out times. Requires attendance officer rights.
	CreateAttendance(checkIn, checkOut time.Time) (int64, error)
	// EditAttendance updates check_in and/or check_out on an attendance
	// record; nil times are left unchanged. Returns the updated record.
	// Requires attendance officer rights.
	EditAttendance(id int64, checkIn, checkOut *time.Time) (*AttendanceRecord, error)
	// GetAttendance returns a single attendance record by ID.
	GetAttendance(id int64) (*AttendanceRecord, error)
	// AttendanceStatus returns the current clock state and today's periods.
	AttendanceStatus() (*AttendanceStatus, error)
	// ListAttendance returns attendance records with check_in in [from, to),
	// plus any still-open records that started before the range.
	ListAttendance(from, to time.Time) ([]AttendanceRecord, error)
	// AttendanceWarning reports another employee of the user with more
	// recent attendance than the one attendance commands use, when no
	// employee is pinned; "" when there is nothing to report.
	AttendanceWarning() (string, error)
}
