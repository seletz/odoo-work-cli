package docsgen

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func sampleNamed(t *testing.T, name string) SampleOutput {
	t.Helper()
	outs, err := RunSamples()
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range outs {
		if o.Sample.Name == name {
			return o
		}
	}
	t.Fatalf("no sample %q", name)
	return SampleOutput{}
}

func TestRunSamples_TableFromDemoState(t *testing.T) {
	o := sampleNamed(t, "projects")
	if o.Code != 0 || !strings.Contains(o.Output, "Lighthouse Portal") {
		t.Fatalf("projects sample: code %d\n%s", o.Code, o.Output)
	}
}

func TestRunSamples_JSONIsValid(t *testing.T) {
	outs, err := RunSamples()
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range outs {
		if !o.Sample.JSON {
			continue
		}
		var v any
		if err := json.Unmarshal([]byte(o.Output), &v); err != nil {
			t.Errorf("%s: output is not JSON: %v\n%s", o.Sample.Name, err, o.Output)
		}
	}
}

func TestRunSamples_ErrorEnvelope(t *testing.T) {
	o := sampleNamed(t, "error-not-found")
	if o.Code != 1 || !strings.Contains(o.Output, `"kind": "not_found"`) && !strings.Contains(o.Output, `"kind":"not_found"`) {
		t.Fatalf("want exit 1 with a not_found envelope, got %d:\n%s", o.Code, o.Output)
	}
}

func TestRunSamples_Deterministic(t *testing.T) {
	a, err := RunSamples()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := RunSamples()
	for i := range a {
		if a[i].Output != b[i].Output {
			t.Errorf("%s differs between runs", a[i].Sample.Name)
		}
	}
}

func TestSample_CommandLineQuotesArgs(t *testing.T) {
	s := Sample{Args: []string{"entries", "add", "--description", "Code review"}}
	if got, want := s.CommandLine(), `odoo-work-cli entries add --description "Code review"`; got != want {
		t.Errorf("CommandLine = %q, want %q", got, want)
	}
}

func TestRunSamples_FeatureSamples(t *testing.T) {
	tests := []struct {
		name string
		code int
		want []string
	}{
		{"doctor", 0, []string{"Backend:    fake", "Ready for api"}},
		{"doctor-json", 0, []string{`"backend": "fake"`}},
		{"doctor-secrets", 0, []string{"Config:     config.toml", "ODOO_PASSWORD", "env", "not set (optional)"}},
		{"doctor-require-api", 0, []string{"Ready for api"}},
		{"doctor-require-web", 1, []string{`"kind": "config"`, "ODOO_WEB_PASSWORD"}},
		{"entries-add-name-dry-run", 0, []string{"Lighthouse Portal (1), by substring"}},
		{"entries-add-ambiguous", 1, []string{`"kind": "ambiguous"`, `"candidates"`, `"company_id": 1`, "Orchard Mobile App"}},
		{"day-week-totals", 0, []string{"Total 2026-03-30 to 2026-04-05"}},
		{"import-dry-run", 0, []string{"Warning: uncategorized in total-recall", "would create 3 entries"}},
		{"import-unmapped", 1, []string{"Category B", "scratch-repo"}},
		{"close-day-emit-batch", 0, []string{`"description"`}},
		{"close-day-emit-batch-warning", 0, []string{"Warning: uncategorized"}},
		{"close-day-dry-run", 0, []string{"would create 4 entries"}},
		{"close-day-book", 0, []string{"Created entry 5003"}},
		{"close-day-before", 0, []string{"Booked:      0:00", "Unbooked:    8:00"}},
		{"close-day-day", 0, []string{"Booked:      8:00", "Unbooked:    0:00"}},
	}
	outs, err := RunSamples()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]SampleOutput{}
	for _, o := range outs {
		byName[o.Sample.Name] = o
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o, ok := byName[tc.name]
			if !ok {
				t.Fatalf("no sample %q", tc.name)
			}
			if o.Code != tc.code {
				t.Errorf("exit code %d, want %d\n%s", o.Code, tc.code, o.Output)
			}
			for _, w := range tc.want {
				if !strings.Contains(o.Output, w) {
					t.Errorf("output lacks %q:\n%s", w, o.Output)
				}
			}
			if strings.Contains(o.Output, "odoo-work-cli-samples-") {
				t.Errorf("output leaks the temporary directory:\n%s", o.Output)
			}
		})
	}
}

// The how-to "Close a day as an agent" shows day.jsonl as the emitted
// batch plus one appended line; the fixture must be exactly that.
func TestFixtures_DayBatchIsEmittedBatchPlusAppendedLine(t *testing.T) {
	emitted := sampleNamed(t, "close-day-emit-batch").Output
	day, err := fixtures.ReadFile("fixtures/day.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	added, err := fixtures.ReadFile("fixtures/meeting.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(day), emitted+string(added); got != want {
		t.Errorf("day.jsonl = %q, want %q", got, want)
	}
}

// The doctor samples must not depend on the host's ODOO_* variables.
func TestRunSamples_IgnoresHostOdooEnv(t *testing.T) {
	t.Setenv("ODOO_WEB_PASSWORD", "host-value")
	o := sampleNamed(t, "doctor-require-web")
	if o.Code != 1 {
		t.Fatalf("host env reached the sample:\n%s", o.Output)
	}
	if got := os.Getenv("ODOO_WEB_PASSWORD"); got != "host-value" {
		t.Errorf("host env not restored: %q", got)
	}
}
