// Package booking is the input format of a batch of timesheet entries: the
// lines of `entries add --file`, one entry each, as JSON Lines or as a JSON
// array. Parse reads them, Validate checks every line without a connection
// and Params is the validation shared with the single `entries add`.
//
// Other producers (an import, a name resolver) build the same Line values,
// so a batch looks the same wherever it comes from.
package booking

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/resolve"
	"github.com/seletz/odoo-work-cli/internal/tui"
)

// Line is one entry of a batch.
type Line struct {
	// N is the 1-based number of the line in the input (of the element,
	// for a JSON array); it names the line in errors.
	N int `json:"-"`
	// Date is the day, YYYY-MM-DD; empty is today.
	Date string `json:"date"`
	// ProjectID is the project to book on.
	ProjectID int64 `json:"project_id,omitempty"`
	// Project names the project instead of ProjectID: an ID, an alias or
	// (a part of) the name, resolved with a connection.
	Project string `json:"project,omitempty"`
	// TaskID is the optional task of that project.
	TaskID int64 `json:"task_id,omitempty"`
	// Task names the task instead of TaskID, like Project.
	Task string `json:"task,omitempty"`
	// Hours is decimal ("2.5") or H:MM ("2:30"); JSON may give a number.
	Hours Hours `json:"hours"`
	// Description is what was done.
	Description string `json:"description"`
}

// Hours is the hours of a line as written: a JSON number or string.
type Hours string

// UnmarshalJSON accepts a number (2.5) or a string ("2:30").
//
// :param b: the JSON value
// :returns: an error for any other JSON type
func (h *Hours) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*h = Hours(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("hours must be a number or a string like \"2:30\", not %s", b)
	}
	*h = Hours(n.String())
	return nil
}

// HasRefs reports whether the line names its project or task by
// reference (Project, Task), which needs a resolver.
//
// :returns: true if Project or Task is set
func (l Line) HasRefs() bool { return l.Project != "" || l.Task != "" }

// check validates the line without a connection. References are checked
// for form only; the parameters keep the IDs as given (0 for a reference).
func (l Line) check() (odoo.TimesheetWriteParams, error) {
	if l.Project != "" && l.ProjectID != 0 {
		return odoo.TimesheetWriteParams{}, apperr.New(apperr.KindValidation, "give the project either as project or as project_id, not both")
	}
	if l.Task != "" && l.TaskID != 0 {
		return odoo.TimesheetWriteParams{}, apperr.New(apperr.KindValidation, "give the task either as task or as task_id, not both")
	}
	if l.Project != "" {
		if err := resolve.CheckRef("project", l.Project); err != nil {
			return odoo.TimesheetWriteParams{}, err
		}
	}
	if l.Task != "" {
		if err := resolve.CheckRef("task", l.Task); err != nil {
			return odoo.TimesheetWriteParams{}, err
		}
	}
	projectID := l.ProjectID
	if l.HasRefs() && projectID == 0 && l.TaskID == 0 {
		// A placeholder: the reference supplies the project later.
		projectID = 1
	}
	p, err := Params(projectID, l.TaskID, l.Date, l.Description, string(l.Hours))
	if err != nil {
		return odoo.TimesheetWriteParams{}, err
	}
	p.ProjectID = l.ProjectID
	return p, nil
}

// Params validates the line and returns the write parameters.
//
// :returns: the parameters, or a validation error
func (l Line) Params() (odoo.TimesheetWriteParams, error) {
	return Params(l.ProjectID, l.TaskID, l.Date, l.Description, string(l.Hours))
}

// Params builds and validates the write parameters of one entry. An empty
// date is today; hours take decimal ("2.5") or H:MM ("2:30") and must be
// greater than zero.
//
// :param projectID: the project, 0 when only the task is given
// :param taskID: the task, 0 for none
// :param date: YYYY-MM-DD or empty
// :param description: what was done
// :param hours: the hours as written
// :returns: the parameters, or a validation error
func Params(projectID, taskID int64, date, description, hours string) (odoo.TimesheetWriteParams, error) {
	if date == "" {
		date = time.Now().Format("2006-01-02")
	} else if _, err := time.Parse("2006-01-02", date); err != nil {
		return odoo.TimesheetWriteParams{}, apperr.New(apperr.KindValidation, "invalid date %q: expected YYYY-MM-DD", date)
	}
	h, err := tui.ParseHours(hours)
	if err != nil {
		return odoo.TimesheetWriteParams{}, apperr.Wrap(apperr.KindValidation, err)
	}
	p := odoo.TimesheetWriteParams{ProjectID: projectID, TaskID: taskID, Date: date, Name: description, Hours: h}
	if err := odoo.ValidateTimesheetParams(p); err != nil {
		return odoo.TimesheetWriteParams{}, err
	}
	return p, nil
}

// LineError is the failure of one line.
type LineError struct {
	// Line is the line number (Line.N).
	Line int
	// Err is what is wrong with it.
	Err error
}

// LinesError returns the validation error for the failed lines of a batch
// of total lines: the message lists every line, the details carry one
// entry per line.
//
// :param total: the number of lines of the batch
// :param errs: the failed lines, in input order
// :returns: the error, of kind validation
func LinesError(total int, errs []LineError) *apperr.Error {
	errs = slices.Clone(errs)
	slices.SortStableFunc(errs, func(a, b LineError) int { return cmp.Compare(a.Line, b.Line) })
	verb := "are"
	if len(errs) == 1 {
		verb = "is"
	}
	noun := "lines"
	if total == 1 {
		noun = "line"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d of %d %s %s invalid; nothing was written:", len(errs), total, noun, verb)
	details := make([]apperr.Detail, 0, len(errs))
	for _, e := range errs {
		fmt.Fprintf(&b, "\n  line %d: %s", e.Line, e.Err)
		details = append(details, apperr.Detail{Line: e.Line, Kind: lineKind(e.Err), Message: e.Err.Error(),
			Candidates: apperr.CandidatesOf(e.Err)})
	}
	return apperr.WithDetails(apperr.New(apperr.KindValidation, "%s", b.String()), details)
}

// lineKind is the kind of the failure of one line: that of a typed error
// (not_found, ambiguous for a reference), else validation.
func lineKind(err error) apperr.Kind {
	var e *apperr.Error
	if errors.As(err, &e) && e.Kind != "" {
		return e.Kind
	}
	return apperr.KindValidation
}

// Batch is a read input: the lines that parse and the errors of those that
// do not.
type Batch struct {
	// Lines are the lines that parse, in input order.
	Lines []Line
	// Errs are the lines that do not parse, in input order.
	Errs []LineError
	// Total is the number of lines (blank lines not counted).
	Total int
}

// Read reads a batch: a JSON array of lines, or JSON Lines (one object per
// line, blank lines skipped). Unknown fields are errors. A line that does
// not parse is collected in Errs, so the other lines can still be checked.
//
// :param r: the input
// :returns: the batch, or a validation error when the input cannot be read,
//
//	holds no lines or is a broken JSON array
func Read(r io.Reader) (Batch, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return Batch{}, apperr.Wrapf(apperr.KindValidation, err, "reading the entries")
	}
	trimmed := bytes.TrimSpace(raw)
	var items []rawItem
	if bytes.HasPrefix(trimmed, []byte("[")) {
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return Batch{}, apperr.New(apperr.KindValidation, "the entries are not a valid JSON array: %v", err)
		}
		for i, a := range arr {
			items = append(items, rawItem{n: i + 1, data: a})
		}
	} else {
		sc := bufio.NewScanner(bytes.NewReader(raw))
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for n := 1; sc.Scan(); n++ {
			if text := bytes.TrimSpace(sc.Bytes()); len(text) > 0 {
				items = append(items, rawItem{n: n, data: bytes.Clone(text)})
			}
		}
		if err := sc.Err(); err != nil {
			return Batch{}, apperr.Wrapf(apperr.KindValidation, err, "reading the entries")
		}
	}
	if len(items) == 0 {
		return Batch{}, apperr.New(apperr.KindValidation, "the input holds no entries")
	}

	b := Batch{Total: len(items)}
	for _, it := range items {
		var l Line
		dec := json.NewDecoder(bytes.NewReader(it.data))
		dec.DisallowUnknownFields()
		err := dec.Decode(&l)
		if err == nil && dec.More() {
			err = fmt.Errorf("more than one JSON value")
		}
		if err != nil {
			b.Errs = append(b.Errs, LineError{Line: it.n, Err: fmt.Errorf("not a valid entry: %w", err)})
			continue
		}
		l.N = it.n
		b.Lines = append(b.Lines, l)
	}
	return b, nil
}

// Parse reads a batch like Read, but fails when any line does not parse.
//
// :param r: the input
// :returns: the lines, or a validation error with one detail per bad line
func Parse(r io.Reader) ([]Line, error) {
	b, err := Read(r)
	if err != nil {
		return nil, err
	}
	if len(b.Errs) > 0 {
		return nil, LinesError(b.Total, b.Errs)
	}
	return b.Lines, nil
}

type rawItem struct {
	n    int
	data []byte
}

// Checked is a line that passed Check, with its write parameters.
type Checked struct {
	Line   Line
	Params odoo.TimesheetWriteParams
}

// Check checks every line without a connection.
//
// :param lines: the batch
// :returns: the valid lines with their parameters, and the errors of the
//
//	others, both in input order
func Check(lines []Line) ([]Checked, []LineError) {
	var ok []Checked
	var errs []LineError
	for _, l := range lines {
		p, err := l.check()
		if err != nil {
			errs = append(errs, LineError{Line: l.N, Err: err})
			continue
		}
		ok = append(ok, Checked{Line: l, Params: p})
	}
	return ok, errs
}

// Validate checks every line without a connection and returns their write
// parameters in order. Nothing is returned unless all lines are valid.
//
// :param lines: the batch
// :returns: the parameters, or a validation error naming every bad line
func Validate(lines []Line) ([]odoo.TimesheetWriteParams, error) {
	ok, errs := Check(lines)
	if len(errs) > 0 {
		return nil, LinesError(len(lines), errs)
	}
	params := make([]odoo.TimesheetWriteParams, 0, len(ok))
	for _, c := range ok {
		params = append(params, c.Params)
	}
	return params, nil
}

// DuplicateLines finds lines of a batch with the same day, project, task
// and description (ignoring surrounding space), the rule of the duplicate
// check against Odoo. lines[i] is the line number of params[i].
//
// :param lines: the line numbers
// :param params: the (resolved) parameters of those lines
// :returns: for each line with duplicates, the other lines, in order
func DuplicateLines(lines []int, params []odoo.TimesheetWriteParams) map[int][]int {
	type key struct {
		date          string
		project, task int64
		description   string
	}
	groups := map[key][]int{}
	for i, p := range params {
		k := key{p.Date, p.ProjectID, p.TaskID, strings.TrimSpace(p.Name)}
		groups[k] = append(groups[k], lines[i])
	}
	out := map[int][]int{}
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		for _, n := range g {
			out[n] = slices.DeleteFunc(slices.Clone(g), func(o int) bool { return o == n })
		}
	}
	return out
}
