package cli

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/odoo"
)

// populated() has entry 11 (1:30) on 2026-07-14 and entry 12 (0:15) on
// 2026-07-15; 2026-07-16 is free.
const (
	lineBooked14 = `{"date":"2026-07-14","project_id":3,"hours":2,"description":"more work"}`
	lineFree16   = `{"date":"2026-07-16","project_id":3,"hours":1,"description":"free day"}`
	warn14       = "2026-07-14: already booked 1:30, this adds 2:00"
)

type warning struct {
	Kind    string `json:"kind"`
	Date    string `json:"date"`
	Line    *int   `json:"line"`
	Message string `json:"message"`
}

type bookedResult struct {
	Days []struct {
		Date          string `json:"date"`
		AlreadyBooked bool   `json:"already_booked"`
	} `json:"days"`
	Warnings []warning `json:"warnings"`
}

func TestEntriesAddBatch_AlreadyBookedDryRun(t *testing.T) {
	tests := []struct {
		name  string
		lines []string
		// booked is already_booked per day, oldest first.
		booked []bool
		want   []string
	}{
		{"booked and free day", []string{lineBooked14, lineFree16}, []bool{true, false}, []string{warn14}},
		{"two lines of one day make one warning", []string{lineBooked14, `{"date":"2026-07-14","project_id":3,"hours":"0:30","description":"x"}`},
			[]bool{true}, []string{"2026-07-14: already booked 1:30, this adds 2:30"}},
		{"free day", []string{lineFree16}, []bool{false}, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := []string{"entries", "add", "--entries", strings.Join(tt.lines, "\n"), "--dry-run"}
			code, out, stderr := execute(t, fakeSetup(populated()), append(args, "--json")...)
			if code != 0 {
				t.Fatalf("exit %d: %s %s", code, out, stderr)
			}
			decodeBatchDryRun(t, out)
			var r bookedResult
			if err := json.Unmarshal(out, &r); err != nil {
				t.Fatal(err)
			}
			var booked []bool
			for _, d := range r.Days {
				booked = append(booked, d.AlreadyBooked)
			}
			if !slices.Equal(booked, tt.booked) {
				t.Errorf("already_booked = %v, want %v", booked, tt.booked)
			}
			if r.Warnings == nil {
				t.Fatalf("warnings is not a list: %s", out)
			}
			got := []string{}
			for _, w := range r.Warnings {
				if w.Kind != "already_booked" || w.Date != "2026-07-14" || w.Line != nil {
					t.Errorf("warning = %+v", w)
				}
				got = append(got, w.Message)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("warnings = %q, want %q", got, tt.want)
			}

			_, out, _ = execute(t, fakeSetup(populated()), args...)
			if want := len(tt.want) > 0; strings.Contains(string(out), "already booked 1:30") != want {
				t.Errorf("table warning, want %v:\n%s", want, out)
			}
			for _, w := range tt.want {
				if !strings.HasPrefix(string(out), "Warning: "+w+"\n") {
					t.Errorf("table does not start with the warning:\n%s", out)
				}
			}
		})
	}
}

// A write warns too, before it writes; the JSON of entries add stays the
// list of created entries, so the warning goes to standard error there.
func TestEntriesAddBatch_AlreadyBookedWrite(t *testing.T) {
	args := []string{"entries", "add", "--entries", lineBooked14}
	code, out, stderr := execute(t, fakeSetup(populated()), args...)
	if code != 0 || !strings.HasPrefix(string(out), "Warning: "+warn14+"\nCreated entry") {
		t.Errorf("exit %d: %s %s", code, out, stderr)
	}
	code, out, stderr = execute(t, fakeSetup(populated()), append(args, "--json")...)
	var list []map[string]any
	if err := json.Unmarshal(out, &list); err != nil || code != 0 || len(list) != 1 {
		t.Fatalf("exit %d %v: %s", code, err, out)
	}
	if stderr != "Warning: "+warn14+"\n" {
		t.Errorf("stderr = %q", stderr)
	}
}

// The warning of a write counts what was booked before this run, also when
// the write then fails.
func TestEntriesAddBatch_AlreadyBookedWarningBeforeFailedWrite(t *testing.T) {
	fake := populated()
	fake.CreateFailAt, fake.CreateErr = 1, errors.New("boom")
	code, out, _ := execute(t, fakeSetup(fake), "entries", "add", "--entries", lineBooked14)
	if code != 1 || !strings.HasPrefix(string(out), "Warning: "+warn14) {
		t.Errorf("exit %d: %s", code, out)
	}
}

func TestEntriesImport_AlreadyBooked(t *testing.T) {
	for _, extra := range [][]string{{"--dry-run"}, nil} {
		fake := populated()
		fake.Timesheets = append(fake.Timesheets, entryOn("2026-04-10", 30, 10.5))
		args := importArgs(t, append([]string{"--date", "2026-04-10", "--json"}, extra...)...)
		code, out, stderr := execute(t, fakeSetup(fake), args...)
		if code != 0 {
			t.Fatalf("exit %d: %s %s", code, out, stderr)
		}
		decodeImport[json.RawMessage](t, out)
		var r bookedResult
		if err := json.Unmarshal(out, &r); err != nil {
			t.Fatal(err)
		}
		want := "2026-04-10: already booked 10:30, this adds 0:45"
		if len(r.Warnings) != 1 || r.Warnings[0].Message != want {
			t.Errorf("%v: warnings = %+v", extra, r.Warnings)
		}
		if extra != nil && (len(r.Days) != 1 || !r.Days[0].AlreadyBooked) {
			t.Errorf("days = %+v", r.Days)
		}
		if stderr != "" {
			t.Errorf("stderr = %q, the warning is in the JSON", stderr)
		}
	}
}

func TestIfUnbooked(t *testing.T) {
	both := lineBooked14 + "\n" + lineFree16
	tests := []struct {
		name    string
		entries string
		extra   []string
		// created are the descriptions of the written entries.
		created []string
		code    int
		message []string
		details []apperr.Detail
	}{
		{name: "free days are booked, booked days refused", entries: both, created: []string{"free day"}, code: 1,
			message: []string{"--if-unbooked: 2026-07-14 already has entries (1:30); line 1 was not booked", "(line 2) was created"},
			details: []apperr.Detail{
				{Line: 1, Kind: apperr.KindValidation, Message: "not booked: 2026-07-14 already has entries"},
				{Line: 2, EntryID: 99, Message: "created"},
			}},
		{name: "every day booked", entries: lineBooked14 + "\n" + `{"date":"2026-07-15","project_id":3,"hours":1,"description":"x"}`, code: 1,
			message: []string{"2026-07-14", "2026-07-15", "nothing was written"},
			details: []apperr.Detail{
				{Line: 1, Kind: apperr.KindValidation, Message: "not booked: 2026-07-14 already has entries"},
				{Line: 2, Kind: apperr.KindValidation, Message: "not booked: 2026-07-15 already has entries"},
			}},
		{name: "free days only", entries: lineFree16, created: []string{"free day"}},
		{name: "dry run of a booked day", entries: both, extra: []string{"--dry-run"}, code: 1,
			message: []string{"2026-07-14 already has entries (1:30)", "nothing was written", "without --dry-run, line 2 would be booked"},
			details: []apperr.Detail{{Line: 1, Kind: apperr.KindValidation, Message: "not booked: 2026-07-14 already has entries"}}},
		{name: "dry run of free days", entries: lineFree16, extra: []string{"--dry-run"}},
		{name: "an invalid line still stops everything", entries: both + "\n" + `{"date":"2026-07-16","project_id":999,"hours":1,"description":"x"}`, code: 1,
			message: []string{"1 of 3 lines is invalid; nothing was written"},
			details: []apperr.Detail{{Line: 3}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := populated()
			args := append([]string{"entries", "add", "--entries", tt.entries, "--if-unbooked", "--json"}, tt.extra...)
			code, out, stderr := execute(t, fakeSetup(fake), args...)
			if code != tt.code {
				t.Fatalf("exit %d, want %d: %s %s", code, tt.code, out, stderr)
			}
			var created []string
			for _, p := range fake.Created {
				created = append(created, p.Name)
			}
			if !slices.Equal(created, tt.created) {
				t.Errorf("created = %q, want %q", created, tt.created)
			}
			if code == 0 {
				return
			}
			e := decodeError(t, out).Error
			if e.Kind != string(apperr.KindValidation) {
				t.Errorf("kind = %s", e.Kind)
			}
			for _, m := range tt.message {
				if !strings.Contains(e.Message, m) {
					t.Errorf("message %q lacks %q", e.Message, m)
				}
			}
			if !slices.Equal(detailLines(e.Details), detailLines(tt.details)) {
				t.Fatalf("details = %+v", e.Details)
			}
			for i, want := range tt.details {
				got := e.Details[i]
				if want.Message != "" && (got.Message != want.Message || got.EntryID != want.EntryID || got.Kind != want.Kind) {
					t.Errorf("detail %d = %+v, want %+v", i, got, want)
				}
			}
		})
	}
}

// In the table output the created entries are listed before the error.
func TestIfUnbooked_Table(t *testing.T) {
	code, out, stderr := execute(t, fakeSetup(populated()), "entries", "add", "--entries", lineBooked14+"\n"+lineFree16, "--if-unbooked")
	if code != 1 || !strings.Contains(string(out), "Created entry 99 (line 2)\nCreated 1 entry (1:00)") {
		t.Errorf("exit %d: %q %q", code, out, stderr)
	}
	if strings.Contains(string(out), "already booked") {
		t.Errorf("a refused day needs no warning: %s", out)
	}
	if !strings.Contains(stderr, "2026-07-14 already has entries") {
		t.Errorf("stderr = %q", stderr)
	}
}

// A write that fails midway still names the refused days.
func TestIfUnbooked_WriteFails(t *testing.T) {
	fake := populated()
	fake.CreateFailAt, fake.CreateErr = 1, errors.New("boom")
	code, out, _ := execute(t, fakeSetup(fake), "entries", "add", "--entries", lineBooked14+"\n"+lineFree16, "--if-unbooked", "--json")
	if code != 1 {
		t.Fatalf("exit %d: %s", code, out)
	}
	e := decodeError(t, out).Error
	for _, m := range []string{"line 2: boom", "2026-07-14 already has entries"} {
		if !strings.Contains(e.Message, m) {
			t.Errorf("message %q lacks %q", e.Message, m)
		}
	}
	if !slices.Equal(detailLines(e.Details), []int{1, 2}) {
		t.Errorf("details = %+v", e.Details)
	}
}

func TestIfUnbooked_Import(t *testing.T) {
	fake := populated()
	fake.Timesheets = append(fake.Timesheets, entryOn("2026-04-09", 30, 10.5))
	code, out, _ := execute(t, fakeSetup(fake), importArgs(t, "--if-unbooked", "--json")...)
	if code != 1 || len(fake.Created) != 1 || fake.Created[0].Date != "2026-04-10" {
		t.Fatalf("exit %d, created %+v: %s", code, fake.Created, out)
	}
	if e := decodeError(t, out).Error; !strings.Contains(e.Message, "2026-04-09 already has entries (10:30)") {
		t.Errorf("message = %q", e.Message)
	}
}

func TestIfUnbooked_Flags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"single entry", []string{"entries", "add", "--project-id", "3", "--hours", "1", "--description", "x", "--if-unbooked"}, "--if-unbooked needs --file or --entries"},
		{"emit batch", importArgs(t, "--if-unbooked", "--emit-batch"), "--emit-batch cannot be used with --if-unbooked"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stderr := execute(t, noSetup(t), tt.args...)
			if code != 1 || !strings.Contains(stderr, tt.want) {
				t.Errorf("exit %d: %s", code, stderr)
			}
		})
	}
}

func TestMCPIfUnbooked(t *testing.T) {
	fake := populated()
	s := newSession(t, nil, fakeSetup(fake), false)
	text, isErr := s.call("entries_add_batch", map[string]any{"if_unbooked": true, "entries": []any{
		map[string]any{"date": "2026-07-14", "project_id": 3, "hours": 1, "description": "x"},
	}})
	if !isErr || !strings.Contains(text, "2026-07-14 already has entries") || len(fake.Created) != 0 {
		t.Errorf("batch: %v %s", isErr, text)
	}
}

// entryOn is a booked entry on project 3.
func entryOn(date string, id int64, hours float64) odoo.TimesheetEntry {
	return odoo.TimesheetEntry{ID: id, Date: date, ProjectID: 3, Name: "booked before", Hours: hours}
}
