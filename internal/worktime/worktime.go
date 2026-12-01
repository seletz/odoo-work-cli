// Package worktime reads the JSON of `total-recall stats --worktime --json`,
// the estimated working time per day and category, and turns it into the
// lines of a batch (booking.Line) with a category → project/task mapping.
package worktime

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/booking"
	"github.com/seletz/odoo-work-cli/internal/config"
)

const source = "total-recall stats --worktime --json"

// Report is the part of a worktime report an import needs.
type Report struct {
	Days []Day `json:"days"`
	// Uncategorized are the projects without a [worktime] rule of
	// total-recall, over the whole report. Such a project is its own
	// category, so its time is in the day cells too.
	Uncategorized []Project `json:"uncategorized"`
}

// Project is the time of one project: of one day cell, or in
// Report.Uncategorized of the whole report (without RoundedSeconds).
type Project struct {
	Project        string `json:"project"`
	Key            string `json:"key"`
	RawSeconds     int64  `json:"raw_seconds"`
	RoundedSeconds int64  `json:"rounded_seconds"`
}

// Uncategorized is time of a project without a category rule, for a warning.
type Uncategorized struct {
	// Day is the day, YYYY-MM-DD; empty when no day cell holds the project.
	Day      string
	Project  string
	Category string
	// Seconds is the rounded time, or the raw time when nothing is booked.
	Seconds int64
	// Text is the booking text of the day cell.
	Text string
	// Line is the number of the batch line that books the time, 0 for none.
	Line int
}

// Day is one local day of the report.
type Day struct {
	Day        string     `json:"day"` // YYYY-MM-DD
	Categories []Category `json:"categories"`
}

// Category is the time of one category on one day.
type Category struct {
	Category string `json:"category"`
	// RoundedSeconds is the time rounded to the grid of the report.
	RoundedSeconds *int64 `json:"rounded_seconds"`
	// Text is the booking text of the cell.
	Text     string    `json:"text"`
	Projects []Project `json:"projects"`
	// Refs are the references of the cell, e.g. issue numbers.
	Refs []string `json:"refs"`
}

// Parse reads and checks a worktime report. Fields an import does not use
// are ignored; the ones it uses must be there, so other JSON (e.g. of
// --workday) is not read as an empty day.
//
// :param r: the JSON
// :returns: the report, or a validation error
func Parse(r io.Reader) (*Report, error) {
	var raw struct {
		Days []struct {
			Day        string      `json:"day"`
			Categories *[]Category `json:"categories"`
		} `json:"days"`
		Uncategorized []Project `json:"uncategorized"`
	}
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return nil, apperr.New(apperr.KindValidation, "the worktime is not valid JSON of %s: %v", source, err)
	}
	if len(raw.Days) == 0 {
		return nil, invalid("it has no days")
	}
	report := &Report{Days: make([]Day, 0, len(raw.Days)), Uncategorized: raw.Uncategorized}
	for i, d := range raw.Days {
		if _, err := time.Parse("2006-01-02", d.Day); err != nil {
			return nil, invalid("day %d: invalid date %q", i+1, d.Day)
		}
		if d.Categories == nil {
			return nil, invalid("%s has no categories", d.Day)
		}
		for _, c := range *d.Categories {
			if c.Category == "" {
				return nil, invalid("%s: category is missing", d.Day)
			}
			if c.RoundedSeconds == nil || *c.RoundedSeconds < 0 {
				return nil, invalid("%s, %q: rounded_seconds is missing or negative", d.Day, c.Category)
			}
		}
		report.Days = append(report.Days, Day{Day: d.Day, Categories: *d.Categories})
	}
	return report, nil
}

func invalid(format string, args ...any) error {
	return apperr.New(apperr.KindValidation, "the input is not the worktime of "+source+": "+format, args...)
}

// Options says what an import takes from a report and how.
type Options struct {
	// Date is the only day to import (YYYY-MM-DD); empty for every day.
	Date string
	// Template is the description template of the lines whose mapping has no
	// description (config.CheckDescriptionTemplate); empty for {text}.
	Template string
}

// MaxDescription is the most characters a description of a line may have; a
// longer one is cut.
const MaxDescription = 500

// Truncated is a description that was cut to MaxDescription characters.
type Truncated struct {
	Day      string
	Category string
	// Line is the number of the batch line.
	Line int
	// Length is the number of characters before the cut.
	Length int
}

// Result is a report mapped to a batch.
type Result struct {
	// Lines are the lines of the batch, in report order, numbered from 1.
	Lines []booking.Line
	// Uncategorized is the time of projects without a category rule, for a
	// warning.
	Uncategorized []Uncategorized
	// Skipped is the time that a mapping with skip = true does not book, in
	// report order.
	Skipped []Skipped
	// Truncated are the lines whose description was cut.
	Truncated []Truncated
}

// Skipped is the time of a category on one day that is deliberately not
// booked.
type Skipped struct {
	Day      string
	Category string
	// Seconds is the rounded time.
	Seconds int64
}

// Import maps the report to the lines of a batch: the category's project
// and task, the description template (the mapping's, else Options.Template,
// else the category text) filled in
// and cut to MaxDescription characters, and the rounded time as hours.
// Categories without time are left out. Every category with time must be
// mapped, by its exact name or by one glob (config.MatchMappings); a mapping
// with skip = true puts it into Result.Skipped instead.
//
// :param mapping: the [[mapping]] tables of the configuration
// :param opts: the options
// :returns: the result, or a validation error, e.g. naming every unmapped
//
//	and every ambiguous category
func (r *Report) Import(mapping []config.CategoryMapping, opts Options) (Result, error) {
	days, err := r.selectDays(opts.Date)
	if err != nil {
		return Result{}, err
	}
	var res Result
	var problems mappingProblems
	for _, d := range days {
		for _, c := range d.Categories {
			if *c.RoundedSeconds == 0 {
				res.Uncategorized = append(res.Uncategorized, r.uncategorizedIn(d.Day, c, 0)...)
				continue
			}
			matches := config.MatchMappings(mapping, c.Category)
			if len(matches) != 1 {
				problems.add(c.Category, matches)
				continue
			}
			m := matches[0]
			if m.Skip {
				res.Skipped = append(res.Skipped, Skipped{Day: d.Day, Category: c.Category, Seconds: *c.RoundedSeconds})
				res.Uncategorized = append(res.Uncategorized, r.uncategorizedIn(d.Day, c, 0)...)
				continue
			}
			text, length := describe(c, cmp.Or(m.Description, opts.Template, "{text}"))
			if length > MaxDescription {
				res.Truncated = append(res.Truncated, Truncated{Day: d.Day, Category: c.Category, Line: len(res.Lines) + 1, Length: length})
			}
			res.Lines = append(res.Lines, booking.Line{
				N: len(res.Lines) + 1, Date: d.Day, ProjectID: m.ProjectID, Project: m.Project, TaskID: m.TaskID, Task: m.Task,
				Hours: hours(*c.RoundedSeconds), Description: text,
			})
			res.Uncategorized = append(res.Uncategorized, r.uncategorizedIn(d.Day, c, len(res.Lines))...)
		}
	}
	if err := problems.err(); err != nil {
		return Result{}, err
	}
	if len(res.Lines) == 0 {
		return Result{}, nothingToBook(res.Skipped)
	}
	res.Uncategorized = append(res.Uncategorized, r.uncategorizedElsewhere()...)
	return res, nil
}

// describe fills template with the values of the day's category and cuts the
// result to MaxDescription characters.
//
// :returns: the description and its length before the cut
func describe(c Category, template string) (string, int) {
	var projects []string
	for _, p := range c.Projects {
		if !slices.Contains(projects, p.Project) {
			projects = append(projects, p.Project)
		}
	}
	text := config.ExpandDescription(template, config.DescriptionFields{
		Text: c.Text, Category: c.Category, Projects: strings.Join(projects, ", "), Refs: strings.Join(c.Refs, ", "),
	})
	runes := []rune(text)
	if len(runes) <= MaxDescription {
		return text, len(runes)
	}
	return strings.TrimRight(string(runes[:MaxDescription-1]), " ") + "…", len(runes)
}

// mappingProblems collects the categories without exactly one mapping, each
// once.
type mappingProblems struct {
	unmapped  []string
	ambiguous []string
}

func (p *mappingProblems) add(category string, matches []config.CategoryMapping) {
	if len(matches) == 0 {
		if q := strconv.Quote(category); !slices.Contains(p.unmapped, q) {
			p.unmapped = append(p.unmapped, q)
		}
		return
	}
	patterns := make([]string, len(matches))
	for i, m := range matches {
		patterns[i] = strconv.Quote(m.Category)
	}
	msg := fmt.Sprintf("category %q matches several [[mapping]] patterns: %s", category, strings.Join(patterns, ", "))
	if !slices.Contains(p.ambiguous, msg) {
		p.ambiguous = append(p.ambiguous, msg)
	}
}

// err is the validation error naming every problem, nil without one.
func (p *mappingProblems) err() error {
	var msgs []string
	if len(p.ambiguous) > 0 {
		msgs = append(msgs, strings.Join(p.ambiguous, "; ")+
			"; nothing was written: make the patterns distinct or add a [[mapping]] with the exact category")
	}
	if len(p.unmapped) > 0 {
		noun := "categories"
		if len(p.unmapped) == 1 {
			noun = "category"
		}
		msgs = append(msgs, fmt.Sprintf("unmapped %s %s; nothing was written: add a [[mapping]] with category and project or project_id (task or task_id optional), or skip = true, for each to the configuration",
			noun, strings.Join(p.unmapped, ", ")))
	}
	if len(msgs) == 0 {
		return nil
	}
	return apperr.New(apperr.KindValidation, "%s", strings.Join(msgs, "\n"))
}

// nothingToBook is the error of a report without a line; it names what was
// skipped.
func nothingToBook(skipped []Skipped) error {
	if len(skipped) == 0 {
		return apperr.New(apperr.KindValidation, "the worktime holds nothing to book: no category has time")
	}
	names := make([]string, len(skipped))
	for i, s := range skipped {
		names[i] = fmt.Sprintf("%s %q (%s)", s.Day, s.Category, hours(s.Seconds))
	}
	return apperr.New(apperr.KindValidation,
		"the worktime holds nothing to book: every category with time is skipped by a [[mapping]] with skip = true: %s",
		strings.Join(names, ", "))
}

// uncategorizedIn is the time of uncategorized projects in the day cell c,
// booked by line (0: the cell is not booked).
func (r *Report) uncategorizedIn(day string, c Category, line int) []Uncategorized {
	var out []Uncategorized
	for _, p := range c.Projects {
		if !slices.ContainsFunc(r.Uncategorized, func(u Project) bool { return u.Key == p.Key }) {
			continue
		}
		seconds := p.RoundedSeconds
		if line == 0 {
			seconds = p.RawSeconds
		}
		if seconds > 0 {
			out = append(out, Uncategorized{Day: day, Project: p.Project, Category: c.Category, Seconds: seconds, Text: c.Text, Line: line})
		}
	}
	return out
}

// uncategorizedElsewhere are the uncategorized projects that no day cell of
// the report holds: their time would be lost without a word.
func (r *Report) uncategorizedElsewhere() []Uncategorized {
	inCell := map[string]bool{}
	for _, d := range r.Days {
		for _, c := range d.Categories {
			for _, p := range c.Projects {
				inCell[p.Key] = true
			}
		}
	}
	var out []Uncategorized
	for _, u := range r.Uncategorized {
		if !inCell[u.Key] && u.RawSeconds > 0 {
			out = append(out, Uncategorized{Project: u.Project, Seconds: u.RawSeconds})
		}
	}
	return out
}

func (r *Report) selectDays(date string) ([]Day, error) {
	if date == "" {
		return r.Days, nil
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return nil, apperr.New(apperr.KindValidation, "invalid date %q: expected YYYY-MM-DD", date)
	}
	for _, d := range r.Days {
		if d.Day == date {
			return []Day{d}, nil
		}
	}
	return nil, apperr.New(apperr.KindValidation, "the worktime has no day %s; it covers %s to %s",
		date, r.Days[0].Day, r.Days[len(r.Days)-1].Day)
}

// hours writes seconds as H:MM, or as decimal hours when they are not
// whole minutes, so the value is never rounded again.
func hours(seconds int64) booking.Hours {
	if seconds%60 == 0 {
		m := seconds / 60
		return booking.Hours(fmt.Sprintf("%d:%02d", m/60, m%60))
	}
	return booking.Hours(strconv.FormatFloat(float64(seconds)/3600, 'f', -1, 64))
}
