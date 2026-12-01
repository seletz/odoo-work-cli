package output

import (
	"math"
	"time"

	"github.com/seletz/odoo-work-cli/internal/odoo"
)

// The types in this file are the stable JSON shapes of the CLI. They are
// decoupled from the odoo package so internal refactorings cannot change
// the output. Every field is always present; optional relations are null
// instead of "" or 0. Field names and types are pinned by the schemas in
// schemas/ — change both together, and only additively.

// Project is a project as printed by projects.
type Project struct {
	ID             int64             `json:"id"`
	Name           string            `json:"name"`
	Active         bool              `json:"active"`
	Customer       *string           `json:"customer"`
	Company        *string           `json:"company"`
	Stage          *string           `json:"stage"`
	ProjectManager *string           `json:"project_manager"`
	ExtraFields    map[string]string `json:"extra_fields"`
}

// Task is a task as printed by tasks.
type Task struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	ProjectID *int64  `json:"project_id"`
	Project   *string `json:"project"`
	Company   *string `json:"company"`
	Stage     *string `json:"stage"`
	Active    bool    `json:"active"`
}

// ResolvedBy says how entries add/update turned the project and the task
// the caller referred to into IDs: id, alias, exact or substring. nil
// means that one was not referred to.
type ResolvedBy struct {
	Project *string `json:"project"`
	Task    *string `json:"task"`
}

// NewResolvedBy returns the resolved_by object of a write, or nil (absent
// in the output) when neither project nor task was referred to.
//
// :param project: the method of the project, "" for none
// :param task: the method of the task, "" for none
// :returns: the object or nil
func NewResolvedBy(project, task string) *ResolvedBy {
	if project == "" && task == "" {
		return nil
	}
	return &ResolvedBy{Project: optString(project), Task: optString(task)}
}

// Entry is a timesheet line as printed by entries, timesheets and
// the entries add/update/delete write commands.
type Entry struct {
	ID          int64   `json:"id"`
	Date        string  `json:"date"`
	ProjectID   *int64  `json:"project_id"`
	Project     *string `json:"project"`
	TaskID      *int64  `json:"task_id"`
	Task        *string `json:"task"`
	Description string  `json:"description"`
	Hours       float64 `json:"hours"`
	Minutes     int64   `json:"minutes"`
	Employee    *string `json:"employee"`
	Status      *string `json:"status"`
	Company     *string `json:"company"`
	// ResolvedBy is only set on the result of entries add and update.
	ResolvedBy *ResolvedBy `json:"resolved_by,omitempty"`
}

// EntryDryRun is the result of entries add/update --dry-run: the entry as it
// would be written (ID is nil for add: it does not exist yet), DryRun is
// always true and Duplicates lists entries of the same day with the same
// project, task and description. Employee, Status and Company are only
// known once Odoo stored the entry; they are filled in where the existing
// entry or the project provides them.
type EntryDryRun struct {
	ID          *int64  `json:"id"`
	Date        string  `json:"date"`
	ProjectID   *int64  `json:"project_id"`
	Project     *string `json:"project"`
	TaskID      *int64  `json:"task_id"`
	Task        *string `json:"task"`
	Description string  `json:"description"`
	Hours       float64 `json:"hours"`
	Minutes     int64   `json:"minutes"`
	Employee    *string `json:"employee"`
	Status      *string `json:"status"`
	Company     *string `json:"company"`
	DryRun      bool    `json:"dry_run"`
	Duplicates  []Entry `json:"duplicates"`
	// ResolvedBy is only set on the result of entries add and update.
	ResolvedBy *ResolvedBy `json:"resolved_by,omitempty"`
}

// NewEntryDryRun converts the proposed entry. e.ID 0 means "not created yet".
func NewEntryDryRun(e odoo.TimesheetEntry, duplicates []odoo.TimesheetEntry) EntryDryRun {
	base := NewEntry(e)
	d := EntryDryRun{
		Date: base.Date, ProjectID: base.ProjectID, Project: base.Project,
		TaskID: base.TaskID, Task: base.Task, Description: base.Description,
		Hours: base.Hours, Minutes: base.Minutes, Employee: base.Employee,
		Status: base.Status, Company: base.Company,
		DryRun: true, Duplicates: NewEntries(duplicates),
	}
	d.ID = optID(e.ID)
	return d
}

// User is the current user as printed by whoami.
type User struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	Login   string  `json:"login"`
	Email   *string `json:"email"`
	Company *string `json:"company"`
	// Employees are the employee records linked to the user.
	Employees []Employee `json:"employees"`
	// Warning is set when attendance may act on another record than expected.
	Warning *string `json:"warning"`
}

// Employee is an employee record of the user as printed by whoami.
type Employee struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	Company *string `json:"company"`
	// Used: attendance commands act on this record.
	Used bool `json:"used"`
	// WebController: Odoo's attendance button acts on this record.
	WebController bool `json:"web_controller"`
	// Pinned: [attendance] in the config pins this record.
	Pinned bool `json:"pinned"`
	// LastAttendance is the newest attendance record, null for none.
	LastAttendance *Attendance `json:"last_attendance"`
}

// Attendance is an attendance record as printed by clock in/out/edit
// and in the periods of clock status. Times are RFC 3339 with the
// local UTC offset.
type Attendance struct {
	ID            int64   `json:"id"`
	EmployeeID    *int64  `json:"employee_id"`
	Employee      *string `json:"employee"`
	CheckIn       string  `json:"check_in"`
	CheckOut      *string `json:"check_out"`
	Running       bool    `json:"running"`
	WorkedHours   float64 `json:"worked_hours"`
	WorkedMinutes int64   `json:"worked_minutes"`
}

// AttendanceEdit is the result of clock edit: the attendance record as it
// is now (the same fields as Attendance, so existing consumers keep
// working) plus Before, the record as it was before the change. Before is
// null when the edit created the record.
type AttendanceEdit struct {
	Attendance
	Before *Attendance `json:"before"`
}

// ClockStatus is the attendance state as printed by clock status.
type ClockStatus struct {
	ClockedIn      bool         `json:"clocked_in"`
	CurrentID      *int64       `json:"current_id"`
	CheckIn        *string      `json:"check_in"`
	ElapsedMinutes *int64       `json:"elapsed_minutes"`
	Periods        []Attendance `json:"periods"`
	TotalHours     float64      `json:"total_hours"`
	TotalMinutes   int64        `json:"total_minutes"`
	// Warning names another employee of the user with more recent
	// attendance when no employee is pinned (#134).
	Warning *string `json:"warning"`
}

// NewProject converts an odoo.ProjectInfo.
func NewProject(p odoo.ProjectInfo) Project {
	extra := map[string]string{}
	for k, v := range p.ExtraFields {
		extra[k] = v
	}
	return Project{
		ID:             p.ID,
		Name:           p.Name,
		Active:         p.Active,
		Customer:       optString(p.Customer),
		Company:        optString(p.Company),
		Stage:          optString(p.Stage),
		ProjectManager: optString(p.ProjectManager),
		ExtraFields:    extra,
	}
}

// NewProjects converts a project list; never returns nil.
func NewProjects(ps []odoo.ProjectInfo) []Project {
	out := make([]Project, 0, len(ps))
	for _, p := range ps {
		out = append(out, NewProject(p))
	}
	return out
}

// NewTask converts an odoo.TaskInfo.
func NewTask(t odoo.TaskInfo) Task {
	return Task{
		ID:        t.ID,
		Name:      t.Name,
		ProjectID: optID(t.ProjectID),
		Project:   optString(t.Project),
		Company:   optString(t.Company),
		Stage:     optString(t.Stage),
		Active:    t.Active,
	}
}

// NewTasks converts a task list; never returns nil.
func NewTasks(ts []odoo.TaskInfo) []Task {
	out := make([]Task, 0, len(ts))
	for _, t := range ts {
		out = append(out, NewTask(t))
	}
	return out
}

// NewEntry converts an odoo.TimesheetEntry.
func NewEntry(e odoo.TimesheetEntry) Entry {
	return Entry{
		ID:          e.ID,
		Date:        e.Date,
		ProjectID:   optID(e.ProjectID),
		Project:     optString(e.Project),
		TaskID:      optID(e.TaskID),
		Task:        optString(e.Task),
		Description: e.Name,
		Hours:       e.Hours,
		Minutes:     minutes(e.Hours),
		Employee:    optString(e.Employee),
		Status:      optString(e.ValidatedStatus),
		Company:     optString(e.Company),
	}
}

// NewEntries converts a timesheet list; never returns nil.
func NewEntries(es []odoo.TimesheetEntry) []Entry {
	out := make([]Entry, 0, len(es))
	for _, e := range es {
		out = append(out, NewEntry(e))
	}
	return out
}

// NewUser converts an odoo.UserInfo.
func NewUser(u odoo.UserInfo) User {
	employees := make([]Employee, 0, len(u.Employees))
	for _, e := range u.Employees {
		emp := Employee{
			ID: e.ID, Name: e.Name, Company: optString(e.Company),
			Used: e.Used, WebController: e.WebController, Pinned: e.Pinned,
		}
		if e.LastAttendance != nil {
			last := NewAttendance(*e.LastAttendance)
			emp.LastAttendance = &last
		}
		employees = append(employees, emp)
	}
	return User{
		ID:        u.ID,
		Name:      u.Name,
		Login:     u.Login,
		Email:     optString(u.Email),
		Company:   optString(u.Company),
		Employees: employees,
		Warning:   optString(u.EmployeeWarning()),
	}
}

// NewAttendance converts an odoo.AttendanceRecord.
func NewAttendance(r odoo.AttendanceRecord) Attendance {
	a := Attendance{
		ID:            r.ID,
		EmployeeID:    optID(r.EmployeeID),
		Employee:      optString(r.Employee),
		CheckIn:       timestamp(r.CheckIn),
		Running:       r.CheckOut == nil,
		WorkedHours:   r.WorkedHours,
		WorkedMinutes: minutes(r.WorkedHours),
	}
	if r.CheckOut != nil {
		s := timestamp(*r.CheckOut)
		a.CheckOut = &s
	}
	return a
}

// NewAttendanceEdit converts the records around a clock edit. before is nil
// when the edit created the record.
func NewAttendanceEdit(before *odoo.AttendanceRecord, after odoo.AttendanceRecord) AttendanceEdit {
	e := AttendanceEdit{Attendance: NewAttendance(after)}
	if before != nil {
		b := NewAttendance(*before)
		e.Before = &b
	}
	return e
}

// NewClockStatus converts an odoo.AttendanceStatus. now is used for the
// elapsed time of a running period.
func NewClockStatus(s *odoo.AttendanceStatus, now time.Time) ClockStatus {
	cs := ClockStatus{
		ClockedIn:    s.ClockedIn,
		CurrentID:    optID(s.CurrentID),
		Periods:      make([]Attendance, 0, len(s.Periods)),
		TotalHours:   s.TotalHours,
		TotalMinutes: minutes(s.TotalHours),
	}
	if s.ClockedIn && s.CheckIn != nil {
		in := timestamp(*s.CheckIn)
		cs.CheckIn = &in
		elapsed := int64(math.Max(0, now.Sub(*s.CheckIn).Minutes()))
		cs.ElapsedMinutes = &elapsed
	}
	for _, p := range s.Periods {
		cs.Periods = append(cs.Periods, NewAttendance(p))
	}
	return cs
}

// timestamp formats t as RFC 3339 in the local zone.
func timestamp(t time.Time) string { return t.Local().Format(time.RFC3339) }

// minutes converts fractional hours to whole minutes, rounded.
func minutes(hours float64) int64 { return int64(math.Round(hours * 60)) }

func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func optID(id int64) *int64 {
	if id <= 0 {
		return nil
	}
	return &id
}

// BatchDryRun is the result of entries add --file --dry-run: one proposal
// per input line and a summary per day. Nothing was written.
type BatchDryRun struct {
	DryRun  bool            `json:"dry_run"`
	Entries []BatchProposal `json:"entries"`
	Days    []BatchDay      `json:"days"`
	// Warnings are never null.
	Warnings []Warning `json:"warnings"`
}

// Kinds of a Warning.
const (
	// WarnAlreadyBooked: the day has entries in Odoo before this batch.
	WarnAlreadyBooked = "already_booked"
	// WarnDescriptionTruncated: entries import cut a long description.
	WarnDescriptionTruncated = "description_truncated"
)

// Warning is something about a batch that is no error but should be seen
// before (or after) writing.
type Warning struct {
	Kind string `json:"kind"`
	Date string `json:"date"`
	// Line is the batch line concerned; null for a whole day.
	Line    *int   `json:"line"`
	Message string `json:"message"`
}

// BatchProposal is the proposal of one input line: an EntryDryRun plus the
// line number, whose duplicates may also be other lines of the batch
// (LineRef) next to existing entries (Entry).
type BatchProposal struct {
	Line int `json:"line"`
	EntryDryRun
	Duplicates []any `json:"duplicates"`
}

// LineRef names another line of the same batch.
type LineRef struct {
	Line int `json:"line"`
}

// NewBatchProposal converts the proposal of line n, its duplicate entries
// and its duplicate lines.
func NewBatchProposal(n int, e odoo.TimesheetEntry, dups []odoo.TimesheetEntry, dupLines []int) BatchProposal {
	p := BatchProposal{Line: n, EntryDryRun: NewEntryDryRun(e, dups), Duplicates: []any{}}
	for _, d := range p.EntryDryRun.Duplicates {
		p.Duplicates = append(p.Duplicates, d)
	}
	for _, l := range dupLines {
		p.Duplicates = append(p.Duplicates, LineRef{Line: l})
	}
	return p
}

// BatchDay sums one day of a batch: the hours of its lines, the hours
// already booked in Odoo, the attended hours and what is left unbooked
// after the batch (attended - booked - batch; negative when overbooked).
type BatchDay struct {
	Date            string  `json:"date"`
	Hours           float64 `json:"hours"`
	Minutes         int64   `json:"minutes"`
	BookedHours     float64 `json:"booked_hours"`
	BookedMinutes   int64   `json:"booked_minutes"`
	AttendedHours   float64 `json:"attended_hours"`
	AttendedMinutes int64   `json:"attended_minutes"`
	UnbookedHours   float64 `json:"unbooked_hours"`
	UnbookedMinutes int64   `json:"unbooked_minutes"`
	// AlreadyBooked is true when the day has entries before the batch.
	AlreadyBooked bool `json:"already_booked"`
}

// NewBatchDay builds the summary of a day from its three sums.
func NewBatchDay(date string, batch, booked, attended float64) BatchDay {
	unbooked := attended - booked - batch
	return BatchDay{
		Date: date, Hours: round2(batch), Minutes: minutes(batch),
		BookedHours: round2(booked), BookedMinutes: minutes(booked),
		AttendedHours: round2(attended), AttendedMinutes: minutes(attended),
		UnbookedHours: round2(unbooked), UnbookedMinutes: minutes(attended) - minutes(booked) - minutes(batch),
	}
}

func round2(h float64) float64 { return math.Round(h*100) / 100 }

// EntryImport is the result of entries import.
type EntryImport struct {
	DryRun bool `json:"dry_run"`
	// Entries are Entry values, or with DryRun BatchProposal values.
	Entries []any `json:"entries"`
	// Days is the summary per day of a dry run; empty after a write.
	Days          []BatchDay      `json:"days"`
	Uncategorized []Uncategorized `json:"uncategorized"`
	// Skipped is never null.
	Skipped []Skipped `json:"skipped"`
	// Warnings are never null; set with DryRun and after a write.
	Warnings []Warning `json:"warnings"`
}

// Skipped is the time of a category on one day that a mapping with
// skip = true does not book.
type Skipped struct {
	Day      string  `json:"day"`
	Category string  `json:"category"`
	Hours    float64 `json:"hours"`
}

// Uncategorized is the time of a project without a category rule in
// total-recall, a warning of entries import.
type Uncategorized struct {
	Day      *string `json:"day"`
	Project  string  `json:"project"`
	Category *string `json:"category"`
	Hours    float64 `json:"hours"`
	Text     string  `json:"text"`
	// Line is the batch line that books the time; null: it is not booked.
	Line *int `json:"line"`
}

// Doctor is the secrets report of doctor. It never holds a secret value.
type Doctor struct {
	Backend     string         `json:"backend"`
	ConfigFiles []string       `json:"config_files"`
	OP          DoctorOP       `json:"op"`
	Secrets     []DoctorSecret `json:"secrets"`
	Ready       DoctorReady    `json:"ready"`
}

// DoctorOP is the outcome of the 1Password call.
type DoctorOP struct {
	State   string  `json:"state"`
	Message *string `json:"message"`
	// Timeout is the effective timeout of the op call, a Go duration;
	// TimeoutSource says where it comes from: env, config or default.
	Timeout       string `json:"timeout"`
	TimeoutSource string `json:"timeout_source"`
	// TimeoutWarning says why ODOO_OP_TIMEOUT is ignored.
	TimeoutWarning *string `json:"timeout_warning"`
}

// DoctorSecret is the state of one secret: where it came from, whether it
// has a value and, if not, why.
type DoctorSecret struct {
	Name      string   `json:"name"`
	Env       string   `json:"env"`
	NeededFor []string `json:"needed_for"`
	Optional  bool     `json:"optional"`
	Source    string   `json:"source"`
	Resolved  bool     `json:"resolved"`
	Problem   *string  `json:"problem"`
	Message   *string  `json:"message"`
}

// DoctorReady says whether the commands of each group can run: api for
// every command that reads or writes Odoo, web for clock in/out without
// --at.
type DoctorReady struct {
	API bool `json:"api"`
	Web bool `json:"web"`
}

// Day is the summary of one day as printed by day.
type Day struct {
	Date    string       `json:"date"`
	Periods []Attendance `json:"periods"`
	Groups  []DayGroup   `json:"groups"`
	DayTotals
}

// DayTotals is the attended, booked and unbooked time of a Day or of all
// days of a DayRange.
type DayTotals struct {
	AttendedHours   float64 `json:"attended_hours"`
	AttendedMinutes int64   `json:"attended_minutes"`
	BookedHours     float64 `json:"booked_hours"`
	BookedMinutes   int64   `json:"booked_minutes"`
	UnbookedHours   float64 `json:"unbooked_hours"`
	UnbookedMinutes int64   `json:"unbooked_minutes"`
	Overbooked      bool    `json:"overbooked"`
}

// DayRange is the result of day --totals: the days and their sum.
type DayRange struct {
	Days  []Day     `json:"days"`
	Total DayTotals `json:"total"`
}

// DayGroup is the entries of one project and task in a Day.
type DayGroup struct {
	ProjectID *int64  `json:"project_id"`
	Project   *string `json:"project"`
	TaskID    *int64  `json:"task_id"`
	Task      *string `json:"task"`
	Hours     float64 `json:"hours"`
	Minutes   int64   `json:"minutes"`
	Entries   []Entry `json:"entries"`
}
