// Package worktime reads the JSON of `total-recall stats --worktime --json`,
// the estimated working time per day and category, and turns it into the
// lines of a batch (booking.Line) with a category → project/task mapping.
package worktime

import (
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
	Text string `json:"text"`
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
	}
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return nil, apperr.New(apperr.KindValidation, "the worktime is not valid JSON of %s: %v", source, err)
	}
	if len(raw.Days) == 0 {
		return nil, invalid("it has no days")
	}
	report := &Report{Days: make([]Day, 0, len(raw.Days))}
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

// Lines maps the report to the lines of a batch, in report order and
// numbered from 1: the category's project and task, the category text as
// description and the rounded time as hours. Categories without time are
// skipped. Every category with time must be mapped, by its exact name.
//
// :param mapping: the [[mapping]] tables of the configuration
// :param date: only this day (YYYY-MM-DD); empty for every day
// :returns: the lines, or a validation error, e.g. naming every unmapped category
func (r *Report) Lines(mapping []config.CategoryMapping, date string) ([]booking.Line, error) {
	days, err := r.selectDays(date)
	if err != nil {
		return nil, err
	}
	byCategory := make(map[string]config.CategoryMapping, len(mapping))
	for _, m := range mapping {
		byCategory[m.Category] = m
	}
	var lines []booking.Line
	var unmapped []string
	for _, d := range days {
		for _, c := range d.Categories {
			if *c.RoundedSeconds == 0 {
				continue
			}
			m, ok := byCategory[c.Category]
			if !ok {
				if q := strconv.Quote(c.Category); !slices.Contains(unmapped, q) {
					unmapped = append(unmapped, q)
				}
				continue
			}
			lines = append(lines, booking.Line{
				N: len(lines) + 1, Date: d.Day, ProjectID: m.ProjectID, TaskID: m.TaskID,
				Hours: hours(*c.RoundedSeconds), Description: c.Text,
			})
		}
	}
	if len(unmapped) > 0 {
		noun := "categories"
		if len(unmapped) == 1 {
			noun = "category"
		}
		return nil, apperr.New(apperr.KindValidation,
			"unmapped %s %s; nothing was written: add a [[mapping]] with category and project_id (task_id optional) for each to the configuration",
			noun, strings.Join(unmapped, ", "))
	}
	if len(lines) == 0 {
		return nil, apperr.New(apperr.KindValidation, "the worktime holds nothing to book: no category has time")
	}
	return lines, nil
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
