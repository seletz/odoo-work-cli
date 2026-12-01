package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/seletz/odoo-work-cli/internal/config"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/odoo/odootest"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/output/outputtest"
)

// TestLoaderFor_AttendancePin: with [attendance] pinned, clock in/out may
// write over XML-RPC, so the web secrets are resolved when configured but
// not required (#134). Without a pin the needs stay as declared.
func TestLoaderFor_AttendancePin(t *testing.T) {
	t.Setenv("ODOO_WORK_CLI_BACKEND", "")
	tests := []struct {
		name  string
		toml  string
		needs config.Needs
		want  config.Needs
	}{
		{"no pin", "", config.NeedAPI | config.NeedWeb, config.NeedAPI | config.NeedWeb},
		{"employee_id", "[attendance]\nemployee_id = 216\n", config.NeedAPI | config.NeedWeb, config.NeedAPI | config.NeedWebOptional},
		{"company", "[attendance]\ncompany = \"A\"\n", config.NeedAPI | config.NeedWeb, config.NeedAPI | config.NeedWebOptional},
		{"api only", "[attendance]\nemployee_id = 216\n", config.NeedAPI, config.NeedAPI},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "c.toml")
			if err := os.WriteFile(path, []byte("url = \"http://x\"\n"+tt.toml), 0o600); err != nil {
				t.Fatal(err)
			}
			var got config.Needs
			setup := func(_ string, needs config.Needs) (*config.Config, odoo.Client, error) {
				got = needs
				return &config.Config{}, &odootest.Fake{}, nil
			}
			if _, _, err := loaderFor("", path, tt.needs, setup)(); err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("needs = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestLoaderFor_BadAttendanceConfig: an invalid [attendance] table is a
// config error before anything connects.
func TestLoaderFor_BadAttendanceConfig(t *testing.T) {
	t.Setenv("ODOO_WORK_CLI_BACKEND", "")
	path := filepath.Join(t.TempDir(), "c.toml")
	if err := os.WriteFile(path, []byte("[attendance]\nemployee_id = 1\ncompany = \"A\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	setup := func(string, config.Needs) (*config.Config, odoo.Client, error) {
		t.Error("setup called despite a bad config")
		return nil, nil, nil
	}
	_, _, err := loaderFor("", path, config.NeedAPI|config.NeedWeb, setup)()
	if err == nil || !strings.Contains(err.Error(), "[attendance]") {
		t.Fatalf("err = %v, want an [attendance] config error", err)
	}
}

// TestClockStatusWarning: the warning about another employee with more
// recent attendance goes to stderr in human mode and into the warning
// field of the JSON (#134).
func TestClockStatusWarning(t *testing.T) {
	const warning = "employee #216 Pat, A has more recent attendance; set [attendance] employee_id = 216"
	tests := []struct {
		name    string
		warning string
	}{
		{"none", ""},
		{"other employee", warning},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup := fakeSetup(&odootest.Fake{AttWarning: tt.warning})

			code, out, stderr := execute(t, setup, "clock", "status")
			if code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			if strings.Contains(string(out), "Warning") {
				t.Errorf("warning on stdout:\n%s", out)
			}
			if got := strings.Contains(stderr, "Warning: "+warning); got != (tt.warning != "") {
				t.Errorf("stderr = %q, want warning %v", stderr, tt.warning != "")
			}

			code, out, stderr = execute(t, setup, "clock", "status", "--json")
			if code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			outputtest.AssertObject(t, output.SchemaClockStatus, out)
			var status output.ClockStatus
			if err := json.Unmarshal(out, &status); err != nil {
				t.Fatal(err)
			}
			if tt.warning == "" && status.Warning != nil || tt.warning != "" && (status.Warning == nil || *status.Warning != tt.warning) {
				t.Errorf("JSON warning = %v, want %q", status.Warning, tt.warning)
			}
			if stderr != "" {
				t.Errorf("stderr in JSON mode: %q", stderr)
			}
		})
	}
}

// TestWhoAmIPinnedAndLastAttendance: whoami shows the last attendance of
// each employee and marks the pinned one, in the table and the JSON (#134).
func TestWhoAmIPinnedAndLastAttendance(t *testing.T) {
	checkIn := time.Date(2026, 12, 1, 7, 30, 0, 0, time.UTC)
	checkOut := checkIn.Add(2 * time.Hour)
	employees := []odoo.UserEmployee{
		{ID: 216, Name: "Pat", Company: "A", Used: true, Pinned: true,
			LastAttendance: &odoo.AttendanceRecord{ID: 5, EmployeeID: 216, CheckIn: checkIn}},
		{ID: 164, Name: "Pat", Company: "B", WebController: true,
			LastAttendance: &odoo.AttendanceRecord{ID: 4, EmployeeID: 164, CheckIn: checkIn.AddDate(0, -1, 0), CheckOut: &checkOut}},
		{ID: 300, Name: "Pat", Company: "C"},
	}
	setup := fakeSetup(&odootest.Fake{User: odoo.UserInfo{ID: 2, Name: "Pat", Login: "pat", Employees: employees}})

	code, out, stderr := execute(t, setup, "whoami")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{
		"  #216  Pat, A [used, pinned]",
		"last: " + checkIn.Local().Format("2006-01-02 15:04") + " (running)",
		"  #164  Pat, B [web]",
		"last: " + checkIn.AddDate(0, -1, 0).Local().Format("2006-01-02 15:04") + " – " + checkOut.Local().Format("2006-01-02 15:04"),
		"  #300  Pat, C\n",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output misses %q:\n%s", want, out)
		}
	}

	code, out, _ = execute(t, setup, "whoami", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	outputtest.AssertObject(t, output.SchemaUser, out)
	var user output.User
	if err := json.Unmarshal(out, &user); err != nil {
		t.Fatal(err)
	}
	if !user.Employees[0].Pinned || user.Employees[1].Pinned {
		t.Errorf("pinned = %v, %v", user.Employees[0].Pinned, user.Employees[1].Pinned)
	}
	last := user.Employees[0].LastAttendance
	if last == nil || last.ID != 5 || !last.Running || last.CheckOut != nil {
		t.Errorf("last attendance of 216 = %+v, want running #5", last)
	}
	if last := user.Employees[1].LastAttendance; last == nil || last.Running || last.CheckOut == nil {
		t.Errorf("last attendance of 164 = %+v, want closed", last)
	}
	if user.Employees[2].LastAttendance != nil {
		t.Errorf("last attendance of 300 = %+v, want null", user.Employees[2].LastAttendance)
	}
}
