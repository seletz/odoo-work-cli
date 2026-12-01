package booking

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/odoo"
)

func TestParams(t *testing.T) {
	today := time.Now().Format("2006-01-02")
	tests := []struct {
		name                     string
		projectID, taskID        int64
		date, description, hours string
		want                     odoo.TimesheetWriteParams
		wantMsg                  string
	}{
		{name: "decimal", projectID: 42, taskID: 7, date: "2026-03-09", description: "coding", hours: "2.5",
			want: odoo.TimesheetWriteParams{ProjectID: 42, TaskID: 7, Date: "2026-03-09", Name: "coding", Hours: 2.5}},
		{name: "H:MM", projectID: 42, date: "2026-03-09", description: "coding", hours: "2:30",
			want: odoo.TimesheetWriteParams{ProjectID: 42, Date: "2026-03-09", Name: "coding", Hours: 2.5}},
		{name: "empty date is today", projectID: 42, description: "coding", hours: "1",
			want: odoo.TimesheetWriteParams{ProjectID: 42, Date: today, Name: "coding", Hours: 1}},
		{name: "bad date", projectID: 42, date: "09/03/2026", description: "coding", hours: "1",
			wantMsg: `invalid date "09/03/2026": expected YYYY-MM-DD`},
		{name: "no project or task", date: "2026-03-09", description: "coding", hours: "1",
			wantMsg: "project ID or task ID is required"},
		{name: "zero hours", projectID: 42, date: "2026-03-09", description: "coding", hours: "0",
			wantMsg: "hours must be greater than zero"},
		{name: "no description", projectID: 42, date: "2026-03-09", hours: "1",
			wantMsg: "description is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Params(tt.projectID, tt.taskID, tt.date, tt.description, tt.hours)
			if tt.wantMsg != "" {
				if err == nil || err.Error() != tt.wantMsg {
					t.Fatalf("error = %v, want %q", err, tt.wantMsg)
				}
				if apperr.KindOf(err) != apperr.KindValidation {
					t.Errorf("kind = %q, want validation", apperr.KindOf(err))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    []Line
		wantErr []apperr.Detail
	}{
		{
			name: "jsonl with blank lines and number or text hours",
			in: `{"date":"2026-04-09","project_id":1,"task_id":13,"hours":1.5,"description":"Review"}

{"date":"2026-04-09","project_id":2,"hours":"0:45","description":"Mail"}
`,
			want: []Line{
				{N: 1, Date: "2026-04-09", ProjectID: 1, TaskID: 13, Hours: "1.5", Description: "Review"},
				{N: 3, Date: "2026-04-09", ProjectID: 2, Hours: "0:45", Description: "Mail"},
			},
		},
		{
			name: "json array, numbered by element",
			in: `[
  {"date":"2026-04-09","project_id":1,"hours":2,"description":"A"},
  {"date":"2026-04-10","project_id":1,"hours":"1","description":"B"}
]`,
			want: []Line{
				{N: 1, Date: "2026-04-09", ProjectID: 1, Hours: "2", Description: "A"},
				{N: 2, Date: "2026-04-10", ProjectID: 1, Hours: "1", Description: "B"},
			},
		},
		{
			name: "every bad line is reported",
			in: `{"date":"2026-04-09","project_id":1,"hours":1,"description":"ok"}
not json
{"date":"2026-04-09","project_id":1,"customer":"x","hours":1,"description":"unknown field"}
{"date":"2026-04-09","project_id":1,"hours":true,"description":"bad hours"}
`,
			wantErr: []apperr.Detail{
				{Line: 2, Kind: apperr.KindValidation},
				{Line: 3, Kind: apperr.KindValidation},
				{Line: 4, Kind: apperr.KindValidation},
			},
		},
		{name: "empty", in: "\n  \n", wantErr: nil},
		{name: "empty array", in: "[]", wantErr: nil},
		{name: "broken array", in: `[{"date":`, wantErr: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(strings.NewReader(tt.in))
			if tt.want == nil {
				if err == nil {
					t.Fatalf("expected an error, got %+v", got)
				}
				if apperr.KindOf(err) != apperr.KindValidation {
					t.Errorf("kind = %q, want validation", apperr.KindOf(err))
				}
				details := apperr.DetailsOf(err)
				if len(details) != len(tt.wantErr) {
					t.Fatalf("details = %+v, want lines %+v", details, tt.wantErr)
				}
				for i, d := range details {
					if d.Line != tt.wantErr[i].Line || d.Kind != tt.wantErr[i].Kind || d.Message == "" {
						t.Errorf("detail %d = %+v, want line %d kind %q", i, d, tt.wantErr[i].Line, tt.wantErr[i].Kind)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("line %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestValidate(t *testing.T) {
	lines := []Line{
		{N: 1, Date: "2026-04-09", ProjectID: 1, Hours: "1:30", Description: "ok"},
		{N: 3, Date: "2026-04-09", ProjectID: 1, Hours: "0", Description: "zero"},
		{N: 4, Date: "April", ProjectID: 1, Hours: "1", Description: "bad date"},
	}
	_, err := Validate(lines)
	if err == nil {
		t.Fatal("expected an error")
	}
	if apperr.KindOf(err) != apperr.KindValidation {
		t.Errorf("kind = %q", apperr.KindOf(err))
	}
	want := "2 of 3 lines are invalid; nothing was written:\n" +
		"  line 3: hours must be greater than zero\n" +
		`  line 4: invalid date "April": expected YYYY-MM-DD`
	if err.Error() != want {
		t.Errorf("message =\n%s\nwant\n%s", err.Error(), want)
	}
	if d := apperr.DetailsOf(err); len(d) != 2 || d[0].Line != 3 || d[1].Line != 4 {
		t.Errorf("details = %+v", d)
	}

	params, err := Validate(lines[:1])
	if err != nil {
		t.Fatal(err)
	}
	if len(params) != 1 || params[0].Hours != 1.5 || params[0].Name != "ok" {
		t.Errorf("params = %+v", params)
	}
}

func TestLinesError(t *testing.T) {
	err := LinesError(3, []LineError{{Line: 2, Err: apperr.New(apperr.KindValidation, "task 9 does not exist")}})
	if err.Error() != "1 of 3 lines is invalid; nothing was written:\n  line 2: task 9 does not exist" {
		t.Errorf("message = %q", err.Error())
	}
}

func TestRead_KeepsGoodLinesAndCollectsBadOnes(t *testing.T) {
	in := `{"date":"2026-04-09","project_id":1,"hours":1,"description":"ok"}
not json

{"date":"2026-04-09","project_id":1,"hours":0,"description":"parses, invalid later"}
{"date":"2026-04-09","bogus":1}
`
	b, err := Read(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if b.Total != 4 {
		t.Errorf("Total = %d, want 4", b.Total)
	}
	if len(b.Lines) != 2 || b.Lines[0].N != 1 || b.Lines[1].N != 4 {
		t.Errorf("Lines = %+v", b.Lines)
	}
	if len(b.Errs) != 2 || b.Errs[0].Line != 2 || b.Errs[1].Line != 5 {
		t.Errorf("Errs = %+v", b.Errs)
	}
	for _, in := range []string{"", "[]", `[{"date":`} {
		if _, err := Read(strings.NewReader(in)); apperr.KindOf(err) != apperr.KindValidation {
			t.Errorf("Read(%q) error = %v, want validation", in, err)
		}
	}
}

func TestCheck(t *testing.T) {
	lines := []Line{
		{N: 1, Date: "2026-04-09", ProjectID: 1, Hours: "1:30", Description: "ok"},
		{N: 3, Date: "2026-04-09", ProjectID: 1, Hours: "0", Description: "zero"},
		{N: 4, Date: "2026-04-09", TaskID: 5, Hours: "2", Description: "task only"},
	}
	ok, errs := Check(lines)
	if len(ok) != 2 || ok[0].Line.N != 1 || ok[0].Params.Hours != 1.5 || ok[1].Line.N != 4 || ok[1].Params.TaskID != 5 {
		t.Errorf("ok = %+v", ok)
	}
	if len(errs) != 1 || errs[0].Line != 3 || errs[0].Err.Error() != "hours must be greater than zero" {
		t.Errorf("errs = %+v", errs)
	}
}

func TestLinesError_SortsByLine(t *testing.T) {
	err := LinesError(5, []LineError{
		{Line: 4, Err: apperr.New(apperr.KindValidation, "b")},
		{Line: 2, Err: apperr.New(apperr.KindValidation, "a")},
	})
	if d := apperr.DetailsOf(err); len(d) != 2 || d[0].Line != 2 || d[1].Line != 4 {
		t.Errorf("details = %+v", d)
	}
	if !strings.HasSuffix(err.Error(), "line 2: a\n  line 4: b") {
		t.Errorf("message = %q", err.Error())
	}
}

func TestDuplicateLines(t *testing.T) {
	p := func(date string, project, task int64, name string) odoo.TimesheetWriteParams {
		return odoo.TimesheetWriteParams{Date: date, ProjectID: project, TaskID: task, Name: name, Hours: 1}
	}
	got := DuplicateLines([]int{1, 2, 4, 6, 7}, []odoo.TimesheetWriteParams{
		p("2026-04-09", 1, 5, "review"),
		p("2026-04-09", 1, 5, " review "), // same after trimming
		p("2026-04-10", 1, 5, "review"),   // other day
		p("2026-04-09", 1, 5, "review"),
		p("2026-04-09", 1, 0, "review"), // no task
	})
	want := map[int][]int{1: {2, 6}, 2: {1, 6}, 6: {1, 2}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestRead_ProjectAndTaskReferences(t *testing.T) {
	b, err := Read(strings.NewReader(`{"date":"2026-04-09","project":"Portal","task":"Code review","hours":1,"description":"a"}
{"date":"2026-04-09","project":"standup","hours":"0:15","description":"b"}
`))
	if err != nil || len(b.Errs) != 0 {
		t.Fatalf("Read: %v %+v", err, b.Errs)
	}
	if l := b.Lines[0]; l.Project != "Portal" || l.Task != "Code review" || l.ProjectID != 0 {
		t.Errorf("line 1 = %+v", l)
	}
	if l := b.Lines[1]; l.Project != "standup" || l.Task != "" {
		t.Errorf("line 2 = %+v", l)
	}
}

func TestCheck_References(t *testing.T) {
	tests := []struct {
		name    string
		line    Line
		wantErr string
	}{
		{name: "project name", line: Line{Project: "Portal", Hours: "1", Description: "x"}},
		{name: "project name and task name", line: Line{Project: "Portal", Task: "review", Hours: "1", Description: "x"}},
		{name: "project ID and task name", line: Line{ProjectID: 1, Task: "review", Hours: "1", Description: "x"}},
		{name: "task alias only", line: Line{Task: "standup", Hours: "1", Description: "x"}},
		{name: "project twice", line: Line{ProjectID: 1, Project: "Portal", Hours: "1", Description: "x"},
			wantErr: "give the project either as project or as project_id, not both"},
		{name: "task twice", line: Line{ProjectID: 1, TaskID: 2, Task: "review", Hours: "1", Description: "x"},
			wantErr: "give the task either as task or as task_id, not both"},
		{name: "blank project", line: Line{Project: "  ", Hours: "1", Description: "x"},
			wantErr: "the project must not be blank"},
		{name: "zero project number", line: Line{Project: "0", Hours: "1", Description: "x"},
			wantErr: `invalid project ID "0": must be a positive integer`},
		{name: "no project at all", line: Line{Hours: "1", Description: "x"},
			wantErr: "project ID or task ID is required"},
		{name: "values still checked", line: Line{Project: "Portal", Hours: "0", Description: "x"},
			wantErr: "hours must be greater than zero"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.line.N, tt.line.Date = 1, "2026-04-09"
			ok, errs := Check([]Line{tt.line})
			if tt.wantErr != "" {
				if len(errs) != 1 || errs[0].Err.Error() != tt.wantErr || apperr.KindOf(errs[0].Err) != apperr.KindValidation {
					t.Fatalf("errs = %+v, want %q", errs, tt.wantErr)
				}
				return
			}
			if len(errs) != 0 || len(ok) != 1 {
				t.Fatalf("errs = %+v", errs)
			}
			// The IDs stay as given; names are resolved with a connection.
			if p := ok[0].Params; p.ProjectID != tt.line.ProjectID || p.TaskID != tt.line.TaskID {
				t.Errorf("params = %+v", p)
			}
			if !ok[0].Line.HasRefs() {
				t.Errorf("HasRefs() = false")
			}
		})
	}
}

func TestLinesError_KeepsKindAndCandidatesPerLine(t *testing.T) {
	amb := &apperr.Error{Kind: apperr.KindAmbiguous, Msg: `project "a" is ambiguous`,
		Candidates: []apperr.Candidate{{ID: 1, Name: "a1"}, {ID: 2, Name: "a2"}}}
	err := LinesError(3, []LineError{
		{Line: 1, Err: apperr.New(apperr.KindNotFound, `no project matches "x"`)},
		{Line: 2, Err: amb},
		{Line: 3, Err: fmt.Errorf("not a valid entry: boom")},
	})
	if apperr.KindOf(err) != apperr.KindValidation {
		t.Errorf("kind = %q", apperr.KindOf(err))
	}
	d := apperr.DetailsOf(err)
	if len(d) != 3 || d[0].Kind != apperr.KindNotFound || d[1].Kind != apperr.KindAmbiguous || d[2].Kind != apperr.KindValidation {
		t.Fatalf("details = %+v", d)
	}
	if len(d[1].Candidates) != 2 || d[1].Candidates[1].Name != "a2" || d[0].Candidates != nil {
		t.Errorf("candidates = %+v / %+v", d[1].Candidates, d[0].Candidates)
	}
}

func TestLine_JSONOmitsUnsetReferences(t *testing.T) {
	tests := []struct {
		line Line
		want string
	}{
		{Line{Date: "2026-04-09", ProjectID: 1, TaskID: 2, Hours: "1", Description: "x"},
			`{"date":"2026-04-09","project_id":1,"task_id":2,"hours":"1","description":"x"}`},
		{Line{Date: "2026-04-09", Project: "Portal", Task: "review", Hours: "1", Description: "x"},
			`{"date":"2026-04-09","project":"Portal","task":"review","hours":"1","description":"x"}`},
	}
	for _, tt := range tests {
		b, err := json.Marshal(tt.line)
		if err != nil || string(b) != tt.want {
			t.Errorf("Marshal = %s, %v; want %s", b, err, tt.want)
		}
	}
}
