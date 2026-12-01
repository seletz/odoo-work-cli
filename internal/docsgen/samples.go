package docsgen

import (
	"bytes"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/seletz/odoo-work-cli/internal/cli"
	"github.com/seletz/odoo-work-cli/internal/odoo/fake"
)

// Sample is one CLI invocation whose output the docs show. Only commands
// whose output does not depend on the wall clock qualify: explicit
// --week/--date flags, no running attendance in the listed range.
type Sample struct {
	Name string
	Args []string
	// JSON marks samples whose stdout is JSON (for highlighting and tests).
	JSON bool
	// Stream keeps only "stdout" or "stderr", for commands whose output
	// the docs redirect into a file. Empty is the default: stdout, plus
	// stderr unless JSON.
	Stream string
	// Setup are commands run before Args against the same state; their
	// output is dropped.
	Setup [][]string
	// Env replaces the fake backend environment: no ODOO_* variable of
	// the host or of the fake setup is set, only these. Only for commands
	// that never connect (doctor).
	Env map[string]string
}

// fixtures are the input files of the samples. An argument that is exactly
// the name of one is replaced by its path in a temporary directory; the
// docs pages include the files themselves.
//
//go:embed fixtures
var fixtures embed.FS

// doctorEnv is the setup of the doctor samples with a secrets table: the
// server coordinates come from config.toml, the API key from the
// environment, and no login password is configured. No [op_secrets], so
// 1Password is never asked.
var doctorEnv = map[string]string{"ODOO_PASSWORD": "example-api-key"}

// closeDaySetup empties Wednesday's bookings, so that the day of the
// how-to "Close a day as an agent" has 8:00 attended and nothing booked.
var closeDaySetup = [][]string{
	{"entries", "delete", "4014"},
	{"entries", "delete", "4015"},
	{"entries", "delete", "4016"},
}

func closeDayBooked() [][]string {
	return append(append([][]string{}, closeDaySetup...), []string{"entries", "add", "--file", "day.jsonl"})
}

// CommandLine returns the invocation as typed in a shell.
//
// :returns: the command line
func (s Sample) CommandLine() string {
	parts := []string{"odoo-work-cli"}
	for _, a := range s.Args {
		if strings.ContainsAny(a, " \"'$") {
			a = fmt.Sprintf("%q", a)
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

// BatchDay is the day.jsonl of the how-to "Book a day in one go"; the
// samples pass it with --entries, the page shows it as a file.
const BatchDay = `{"date":"2026-04-07","project_id":1,"task_id":13,"hours":"0:30","description":"Review fuzzy matching"}
{"date":"2026-04-07","project":"internal","task":"meetings","hours":1,"description":"Weekly sync"}
`

// BatchDayInvalid has four kinds of mistakes (a value, a task of another
// project, an unknown field, an ambiguous name), all reported in one round.
const BatchDayInvalid = `{"date":"2026-04-07","project_id":1,"task_id":13,"hours":"2:00","description":"Review fuzzy matching"}
{"date":"2026-04-07","project_id":2,"task_id":22,"hours":0,"description":"Answer support mail"}
{"date":"2026-04-07","project_id":1,"task_id":22,"hours":4.5,"description":"Release preparation"}
{"date":"2026-04-07","project_id":2,"hours":1,"descripton":"Typo in a field name"}
{"date":"2026-04-07","project":"or","hours":1,"description":"Planning"}
`

// Samples are the CLI outputs of the docs, written to docs/assets/cli.
var Samples = []Sample{
	{Name: "whoami", Args: []string{"whoami"}},
	{Name: "projects", Args: []string{"projects"}},
	{Name: "projects-search-json", Args: []string{"projects", "--search", "portal", "--json"}, JSON: true},
	{Name: "tasks", Args: []string{"tasks", "1"}},
	{Name: "timesheets", Args: []string{"timesheets", "--week", DemoWeek}},
	{Name: "entries-date", Args: []string{"entries", "--date", "2026-04-08"}},
	{Name: "entries-date-json", Args: []string{"entries", "--date", "2026-04-09", "--json"}, JSON: true},
	{Name: "entries-add-dry-run", Args: []string{"entries", "add", "--project-id", "1", "--task-id", "13",
		"--date", "2026-04-09", "--hours", "1:30", "--description", "Review fuzzy matching", "--dry-run"}},
	{Name: "entries-add-dry-run-json", Args: []string{"entries", "add", "--project-id", "1", "--task-id", "13",
		"--date", "2026-04-09", "--hours", "1:30", "--description", "Review fuzzy matching", "--dry-run", "--json"}, JSON: true},
	{Name: "entries-add", Args: []string{"entries", "add", "--project-id", "2", "--task-id", "22",
		"--date", "2026-04-09", "--hours", "0:45", "--description", "Answer support mail"}},
	{Name: "entries-add-batch-dry-run", Args: []string{"entries", "add", "--entries", BatchDay, "--dry-run"}},
	{Name: "entries-add-batch-dry-run-json", Args: []string{"entries", "add", "--entries", BatchDay, "--dry-run", "--json"}, JSON: true},
	{Name: "entries-add-batch", Args: []string{"entries", "add", "--entries", BatchDay}},
	{Name: "entries-add-batch-invalid", Args: []string{"entries", "add", "--entries", BatchDayInvalid, "--json"}, JSON: true},
	{Name: "day-week-totals", Args: []string{"day", "--week", "2026-W14", "--skip-empty", "--totals"}},
	{Name: "entries-add-name-dry-run", Args: []string{"entries", "add", "--project", "lighthouse", "--task", "review",
		"--date", "2026-04-09", "--hours", "0:30", "--description", "Review ranking", "--dry-run"}},
	{Name: "entries-add-ambiguous", Args: []string{"entries", "add", "--project", "or",
		"--date", "2026-04-09", "--hours", "1", "--description", "Review ranking", "--dry-run", "--json"}, JSON: true},
	{Name: "doctor", Args: []string{"doctor"}},
	{Name: "doctor-json", Args: []string{"doctor", "--json"}, JSON: true},
	{Name: "doctor-secrets", Args: []string{"--config", "config.toml", "doctor"}, Env: doctorEnv},
	{Name: "doctor-require-api", Args: []string{"--config", "config.toml", "doctor", "--require", "api"}, Env: doctorEnv},
	{Name: "doctor-require-web", Args: []string{"--config", "config.toml", "doctor", "--require", "web", "--json"}, Env: doctorEnv, JSON: true},
	{Name: "import-dry-run", Args: []string{"--config", "mapping.toml", "entries", "import", "--worktime", "worktime.json", "--dry-run"}, Setup: closeDaySetup},
	{Name: "import-unmapped", Args: []string{"--config", "mapping-partial.toml", "entries", "import", "--worktime", "worktime.json", "--dry-run"}},
	{Name: "close-day-before", Args: []string{"day", "--date", "2026-04-08"}, Setup: closeDaySetup},
	{Name: "close-day-emit-batch", Args: []string{"--config", "mapping.toml", "entries", "import", "--worktime", "worktime.json", "--emit-batch"}, Stream: "stdout"},
	{Name: "close-day-emit-batch-warning", Args: []string{"--config", "mapping.toml", "entries", "import", "--worktime", "worktime.json", "--emit-batch"}, Stream: "stderr"},
	{Name: "close-day-dry-run", Args: []string{"entries", "add", "--file", "day.jsonl", "--dry-run"}, Setup: closeDaySetup},
	{Name: "close-day-book", Args: []string{"entries", "add", "--file", "day.jsonl"}, Setup: closeDaySetup},
	{Name: "close-day-day", Args: []string{"day", "--date", "2026-04-08"}, Setup: closeDayBooked()},
	{Name: "day-date", Args: []string{"day", "--date", "2026-04-08"}},
	{Name: "day-date-json", Args: []string{"day", "--date", "2026-04-08", "--json"}, JSON: true},
	{Name: "clock-add-conflict", Args: []string{"clock", "add", "--date", "2026-04-08", "--in", "11:00", "--out", "13:00"}},
	{Name: "clock-list-week", Args: []string{"clock", "list", "--week", "2026-W14"}},
	{Name: "clock-list-date-json", Args: []string{"clock", "list", "--date", "2026-04-08", "--json"}, JSON: true},
	{Name: "error-not-found", Args: []string{"entries", "delete", "999", "--json"}, JSON: true},
	{Name: "error-validation", Args: []string{"entries", "add", "--project-id", "1", "--hours", "abc", "--description", "x", "--json"}, JSON: true},
}

// SampleOutput is the result of running a Sample.
type SampleOutput struct {
	Sample Sample
	Output string // stdout, plus stderr for table output
	Code   int
}

// RunSamples runs every one of Samples in-process against a fresh copy of
// the demo state with the fake backend.
//
// :returns: the outputs in the order of Samples
func RunSamples() ([]SampleOutput, error) {
	dir, err := os.MkdirTemp("", "odoo-work-cli-samples-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := writeFixtures(dir); err != nil {
		return nil, err
	}
	defer isolateOdooEnv()()

	out := make([]SampleOutput, 0, len(Samples))
	for i, s := range Samples {
		o, err := runSample(s, dir, filepath.Join(dir, fmt.Sprintf("state-%d.json", i)))
		if err != nil {
			return nil, fmt.Errorf("sample %s: %w", s.Name, err)
		}
		out = append(out, o)
	}
	return out, nil
}

// runSample runs the setup and the command of s against a new demo state.
func runSample(s Sample, dir, state string) (SampleOutput, error) {
	env := s.Env
	if env == nil {
		if err := WriteDemoState(state); err != nil {
			return SampleOutput{}, err
		}
		env = map[string]string{
			fake.BackendEnvVar:    "fake",
			fake.StateEnvVar:      state,
			"ODOO_WORK_CLI_NO_OP": "1",
		}
	}
	defer setenv(env)()

	for _, args := range s.Setup {
		var buf bytes.Buffer
		if code := cli.Run(fixtureArgs(args, dir), &buf, &buf); code != 0 {
			return SampleOutput{}, fmt.Errorf("setup %q failed:\n%s", args, buf.String())
		}
	}
	var stdout, stderr bytes.Buffer
	code := cli.Run(fixtureArgs(s.Args, dir), &stdout, &stderr)
	var text string
	switch {
	case s.Stream == "stderr":
		text = stderr.String()
	case s.Stream == "stdout" || s.JSON:
		text = stdout.String()
	default:
		text = stdout.String() + stderr.String()
	}
	text = strings.ReplaceAll(text, dir+string(filepath.Separator), "")
	return SampleOutput{Sample: s, Output: text, Code: code}, nil
}

// writeFixtures copies the embedded fixtures into dir.
func writeFixtures(dir string) error {
	files, err := fixtures.ReadDir("fixtures")
	if err != nil {
		return err
	}
	for _, f := range files {
		data, err := fixtures.ReadFile("fixtures/" + f.Name())
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, f.Name()), data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// fixtureArgs replaces fixture names by their paths in dir.
func fixtureArgs(args []string, dir string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = a
		if _, err := fixtures.ReadFile("fixtures/" + a); err == nil {
			out[i] = filepath.Join(dir, a)
		}
	}
	return out
}

// isolateOdooEnv unsets every ODOO_* variable, so no sample depends on the
// host, and returns a function that restores them.
func isolateOdooEnv() func() {
	old := map[string]string{}
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "ODOO_") {
			old[k] = v
			_ = os.Unsetenv(k)
		}
	}
	return func() {
		for k, v := range old {
			_ = os.Setenv(k, v)
		}
	}
}

// setenv sets vars and returns a function that restores their previous
// values.
func setenv(vars map[string]string) func() {
	old := map[string]*string{}
	for k := range vars {
		old[k] = nil
		if v, ok := os.LookupEnv(k); ok {
			old[k] = &v
		}
	}
	for k, v := range vars {
		_ = os.Setenv(k, v)
	}
	return func() {
		for k, v := range old {
			if v == nil {
				_ = os.Unsetenv(k)
			} else {
				_ = os.Setenv(k, *v)
			}
		}
	}
}

// WriteSamples writes one <name>.txt per sample into dir and removes
// stale ones.
//
// :param dir: the output directory (docs/assets/cli)
// :param outs: the sample outputs
// :returns: an error if writing fails
func WriteSamples(dir string, outs []SampleOutput) error {
	files := map[string][]byte{}
	for _, o := range outs {
		files[o.Sample.Name+".txt"] = []byte(strings.TrimRight(o.Output, "\n") + "\n")
	}
	return writeDir(dir, ".txt", files)
}
