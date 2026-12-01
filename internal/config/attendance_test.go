package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadFromTOML_Attendance(t *testing.T) {
	tests := []struct {
		name    string
		toml    string
		want    AttendanceConfig
		wantErr string
	}{
		{name: "none", toml: `url = "x"`},
		{name: "employee_id", toml: "[attendance]\nemployee_id = 216\n", want: AttendanceConfig{EmployeeID: 216}},
		{name: "company", toml: "[attendance]\ncompany = \"Company A\"\n", want: AttendanceConfig{Company: "Company A"}},
		{name: "both", toml: "[attendance]\nemployee_id = 216\ncompany = \"Company A\"\n", wantErr: "both employee_id and company"},
		{name: "negative id", toml: "[attendance]\nemployee_id = -1\n", wantErr: "employee_id"},
		{name: "blank company", toml: "[attendance]\ncompany = \"  \"\n", wantErr: "company"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "c.toml")
			if err := os.WriteFile(path, []byte(tt.toml), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadFromTOML(path)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || !strings.Contains(err.Error(), "[attendance]") {
					t.Fatalf("err = %v, want one naming [attendance] and %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Attendance != tt.want {
				t.Errorf("Attendance = %+v, want %+v", cfg.Attendance, tt.want)
			}
		})
	}
}

func TestMerge_Attendance(t *testing.T) {
	tests := []struct {
		name          string
		base, overlay AttendanceConfig
		want          AttendanceConfig
	}{
		{name: "empty overlay keeps base", base: AttendanceConfig{EmployeeID: 1}, want: AttendanceConfig{EmployeeID: 1}},
		{name: "overlay id replaces company", base: AttendanceConfig{Company: "A"}, overlay: AttendanceConfig{EmployeeID: 2}, want: AttendanceConfig{EmployeeID: 2}},
		{name: "overlay company replaces id", base: AttendanceConfig{EmployeeID: 2}, overlay: AttendanceConfig{Company: "B"}, want: AttendanceConfig{Company: "B"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Config{Attendance: tt.base}
			c.Merge(&Config{Attendance: tt.overlay})
			if c.Attendance != tt.want {
				t.Errorf("Attendance = %+v, want %+v", c.Attendance, tt.want)
			}
		})
	}
}

func TestAttendanceConfig_Pinned(t *testing.T) {
	if (AttendanceConfig{}).Pinned() {
		t.Error("empty config is pinned")
	}
	if !(AttendanceConfig{EmployeeID: 1}).Pinned() || !(AttendanceConfig{Company: "A"}).Pinned() {
		t.Error("employee_id or company is not pinned")
	}
}

func TestNeeds_ForAttendance(t *testing.T) {
	pinned := AttendanceConfig{EmployeeID: 216}
	tests := []struct {
		name  string
		needs Needs
		att   AttendanceConfig
		want  Needs
	}{
		{name: "no pin keeps web", needs: NeedAPI | NeedWeb, want: NeedAPI | NeedWeb},
		{name: "pin makes web optional", needs: NeedAPI | NeedWeb, att: pinned, want: NeedAPI | NeedWebOptional},
		{name: "api only unchanged", needs: NeedAPI, att: pinned, want: NeedAPI},
		{name: "web optional unchanged", needs: NeedAPI | NeedWebOptional, att: pinned, want: NeedAPI | NeedWebOptional},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.needs.ForAttendance(tt.att); got != tt.want {
				t.Errorf("ForAttendance = %v, want %v", got, tt.want)
			}
		})
	}
}
