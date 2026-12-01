package odoo

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/config"
)

// pinEmployees answers the hr.employee search: 7 in "Other GmbH" (where
// the attendance is kept), 9 in "Current GmbH" (the web controller's).
func pinEmployees() string {
	emp := func(id int64, name, company string) string {
		return xmlInt("id", id) + xmlString("name", name) + xmlMany2One("company_id", id+100, company)
	}
	return xmlRecords(emp(7, "Pat (Other)", "Other GmbH"), emp(9, "Pat", "Current GmbH"))
}

// TestAttendance_PinnedEmployee: with [attendance] set, attendance is read
// for the pinned employee, not res.users.employee_id (#134).
func TestAttendance_PinnedEmployee(t *testing.T) {
	tests := []struct {
		name         string
		pin          config.AttendanceConfig
		employees    string
		wantEmployee string
		wantKind     apperr.Kind
		wantMsg      []string
	}{
		{name: "employee_id", pin: config.AttendanceConfig{EmployeeID: 7}, wantEmployee: "7"},
		{name: "employee_id of the web employee", pin: config.AttendanceConfig{EmployeeID: 9}, wantEmployee: "9"},
		{name: "company", pin: config.AttendanceConfig{Company: "other gmbh"}, wantEmployee: "7"},
		{name: "unknown employee_id", pin: config.AttendanceConfig{EmployeeID: 99},
			wantKind: apperr.KindConfig, wantMsg: []string{"employee_id = 99", "#7", "Other GmbH", "#9"}},
		{name: "unknown company", pin: config.AttendanceConfig{Company: "Nope AG"},
			wantKind: apperr.KindConfig, wantMsg: []string{`company = "Nope AG"`, "Other GmbH"}},
		{name: "company with two employees", pin: config.AttendanceConfig{Company: "Same"},
			employees: xmlRecords(
				xmlInt("id", 7)+xmlString("name", "A")+xmlMany2One("company_id", 1, "Same"),
				xmlInt("id", 8)+xmlString("name", "B")+xmlMany2One("company_id", 1, "Same")),
			wantKind: apperr.KindConfig, wantMsg: []string{"2 employees", "employee_id"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			employees := tt.employees
			if employees == "" {
				employees = pinEmployees()
			}
			var reads []string
			if tt.wantKind == "" {
				reads = []string{emptyArrayResponse, emptyArrayResponse}
			}
			xml := &attendanceWriteMock{t: t, userResp: userWithEmployee(9), employeeResp: employees, attSearch: reads}
			client := xml.client(t)
			client.SetAttendance(tt.pin)

			_, err := client.AttendanceStatus()

			if tt.wantKind != "" {
				if got := apperr.KindOf(err); got != tt.wantKind {
					t.Fatalf("kind = %q, want %q (%v)", got, tt.wantKind, err)
				}
				for _, s := range tt.wantMsg {
					if !strings.Contains(err.Error(), s) {
						t.Errorf("error %q does not contain %q", err, s)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("AttendanceStatus: %v", err)
			}
			got := strings.Join(queriedEmployees(xml.attQueryBodies), " ")
			if want := tt.wantEmployee + " " + tt.wantEmployee; got != want {
				t.Errorf("attendance queried for %q, want %q", got, want)
			}
		})
	}
}

// TestClock_PinnedOtherEmployee: when the pinned employee is not the one
// the web controller acts on, clock in/out write the record over XML-RPC
// at the current time and never use the web toggle, which would act on the
// other employee. Without a web password that still works (#134).
func TestClock_PinnedOtherEmployee(t *testing.T) {
	const in = "2026-07-16 06:00:00"
	open := attRecordResponse(50, in, "", 0)
	closed := attRecordResponse(50, in, "2026-07-16 10:30:00", 4.5)

	t.Run("clock out closes the pinned record", func(t *testing.T) {
		xml := &attendanceWriteMock{t: t, userResp: userWithEmployee(9), employeeResp: pinEmployees(),
			attSearch: []string{emptyArrayResponse, open, closed}, writeResp: writeOKResponse}
		web := &mockOdooServer{db: "testdb", login: "test@example.com", password: "web-pw"}
		client := toggleClient(t, xml, web, "")
		client.SetAttendance(config.AttendanceConfig{EmployeeID: 7})

		before := time.Now().UTC().Add(-time.Second)
		rec, err := client.ClockOut()
		if err != nil {
			t.Fatalf("ClockOut: %v", err)
		}
		if rec.ID != 50 {
			t.Errorf("record = %d, want 50", rec.ID)
		}
		if web.attCalls != 0 || web.logins != 0 {
			t.Errorf("web session used: %d toggles, %d logins", web.attCalls, web.logins)
		}
		if !strings.Contains(xml.writeBody, "<int>50</int>") || !strings.Contains(xml.writeBody, "check_out") {
			t.Errorf("write body does not close record 50: %s", xml.writeBody)
		}
		if !strings.Contains(xml.writeBody, before.Format("2006-01-02 15:")) {
			t.Errorf("write body has no current check_out (%s): %s", before.Format("2006-01-02 15:04"), xml.writeBody)
		}
		if got := strings.Join(queriedEmployees(xml.attQueryBodies[:2]), " "); got != "7 7" {
			t.Errorf("status read for %q, want 7 7", got)
		}
	})

	t.Run("clock in creates a record for the pinned employee", func(t *testing.T) {
		xml := &attendanceWriteMock{t: t, userResp: userWithEmployee(9), employeeResp: pinEmployees(),
			attSearch: []string{emptyArrayResponse, emptyArrayResponse}, createResp: intResponse(51)}
		web := &mockOdooServer{db: "testdb", login: "test@example.com", password: "web-pw"}
		client := toggleClient(t, xml, web, "")
		client.SetAttendance(config.AttendanceConfig{Company: "Other GmbH"})

		id, err := client.ClockIn()
		if err != nil {
			t.Fatalf("ClockIn: %v", err)
		}
		if id != 51 {
			t.Errorf("id = %d, want 51", id)
		}
		if web.attCalls != 0 || web.logins != 0 {
			t.Errorf("web session used: %d toggles, %d logins", web.attCalls, web.logins)
		}
		if !regexp.MustCompile(`<name>employee_id</name>\s*<value>\s*<int>7</int>`).MatchString(xml.createBody) {
			t.Errorf("not created for employee 7: %s", xml.createBody)
		}
	})

	t.Run("clock in while the pinned employee is running is a conflict", func(t *testing.T) {
		xml := &attendanceWriteMock{t: t, userResp: userWithEmployee(9), employeeResp: pinEmployees(),
			attSearch: []string{emptyArrayResponse, open}}
		web := &mockOdooServer{db: "testdb"}
		client := toggleClient(t, xml, web, "")
		client.SetAttendance(config.AttendanceConfig{EmployeeID: 7})

		_, err := client.ClockIn()
		if apperr.KindOf(err) != apperr.KindConflict {
			t.Fatalf("err = %v, want conflict", err)
		}
	})

	t.Run("pin on the web employee keeps the toggle", func(t *testing.T) {
		xml := &attendanceWriteMock{t: t, userResp: userWithEmployee(9), employeeResp: pinEmployees(),
			attSearch: []string{emptyArrayResponse, open, closed}}
		web := &mockOdooServer{db: "testdb", login: "test@example.com", password: "web-pw"}
		client := toggleClient(t, xml, web, "web-pw")
		client.SetAttendance(config.AttendanceConfig{EmployeeID: 9})

		if _, err := client.ClockOut(); err != nil {
			t.Fatalf("ClockOut: %v", err)
		}
		if web.attCalls != 1 {
			t.Errorf("toggle calls = %d, want 1", web.attCalls)
		}
		if got := strings.Join(queriedEmployees(xml.attQueryBodies[:2]), " "); got != "9 9" {
			t.Errorf("status read for %q, want 9 9", got)
		}
	})

	t.Run("pin on the web employee without web password", func(t *testing.T) {
		xml := &attendanceWriteMock{t: t, userResp: userWithEmployee(9), employeeResp: pinEmployees()}
		web := &mockOdooServer{db: "testdb"}
		client := toggleClient(t, xml, web, "")
		client.SetAttendance(config.AttendanceConfig{EmployeeID: 9})

		_, err := client.ClockOut()
		if apperr.KindOf(err) != apperr.KindConfig {
			t.Fatalf("err = %v, want config (no web password)", err)
		}
		if web.attCalls != 0 {
			t.Errorf("toggle calls = %d, want 0", web.attCalls)
		}
	})
}

// lastAttendance answers the per-employee "newest record" query.
func lastAttendance(id, employee int64, checkIn, checkOut string) string {
	out := "<member><name>check_out</name><value><boolean>0</boolean></value></member>"
	if checkOut != "" {
		out = xmlString("check_out", checkOut)
	}
	return xmlRecords(xmlInt("id", id) + xmlMany2One("employee_id", employee, "Pat") +
		xmlString("check_in", checkIn) + out)
}

// TestAttendanceWarning: without a pin, another linked employee with more
// recent attendance than the used one is reported with the config option
// that pins it (#134). With a pin there is nothing to report.
func TestAttendanceWarning(t *testing.T) {
	tests := []struct {
		name      string
		pin       config.AttendanceConfig
		employees string
		last      []string // newest record of 7, then of 9
		want      []string // substrings; nil means no warning
	}{
		{name: "other employee more recent", employees: pinEmployees(),
			last: []string{lastAttendance(1, 7, "2026-07-16 06:00:00", ""), lastAttendance(2, 9, "2026-05-01 06:00:00", "2026-05-01 07:00:00")},
			want: []string{"#7", "[attendance] employee_id = 7", "#9"}},
		{name: "other employee has none", employees: pinEmployees(),
			last: []string{emptyArrayResponse, lastAttendance(2, 9, "2026-05-01 06:00:00", "")}},
		{name: "used employee more recent", employees: pinEmployees(),
			last: []string{lastAttendance(1, 7, "2026-05-01 06:00:00", "2026-05-01 07:00:00"), lastAttendance(2, 9, "2026-07-16 06:00:00", "")}},
		{name: "used employee has none", employees: pinEmployees(),
			last: []string{lastAttendance(1, 7, "2026-05-01 06:00:00", "2026-05-01 07:00:00"), emptyArrayResponse},
			want: []string{"employee_id = 7"}},
		{name: "one employee", employees: xmlRecords(xmlInt("id", 9) + xmlString("name", "Pat"))},
		{name: "pinned", pin: config.AttendanceConfig{EmployeeID: 9}, employees: pinEmployees()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			xml := &attendanceWriteMock{t: t, userResp: userWithEmployee(9), employeeResp: tt.employees, attSearch: tt.last}
			client := xml.client(t)
			client.SetAttendance(tt.pin)

			got, err := client.AttendanceWarning()
			if err != nil {
				t.Fatalf("AttendanceWarning: %v", err)
			}
			if tt.want == nil && got != "" {
				t.Errorf("unexpected warning %q", got)
			}
			for _, s := range tt.want {
				if !strings.Contains(got, s) {
					t.Errorf("warning %q does not contain %q", got, s)
				}
			}
			if len(xml.attSearch) != 0 {
				t.Errorf("%d attendance answers left unread", len(xml.attSearch))
			}
		})
	}
}

// TestWhoAmI_LastAttendanceAndPin: whoami reports the newest attendance of
// each employee and marks the pinned one, which is also the used one.
func TestWhoAmI_LastAttendanceAndPin(t *testing.T) {
	user := xmlRecords(xmlInt("id", 42) + xmlString("name", "Pat") + xmlString("login", "test@example.com") +
		xmlMany2One("employee_id", 9, "Pat"))
	xml := &attendanceWriteMock{t: t, userResp: user, employeeResp: pinEmployees(),
		attSearch: []string{lastAttendance(1, 7, "2026-07-16 06:00:00", ""), emptyArrayResponse}}
	client := xml.client(t)
	client.SetAttendance(config.AttendanceConfig{EmployeeID: 7})

	info, err := client.WhoAmI()
	if err != nil {
		t.Fatalf("WhoAmI: %v", err)
	}
	if len(info.Employees) != 2 {
		t.Fatalf("employees = %+v", info.Employees)
	}
	pinned, web := info.Employees[0], info.Employees[1]
	if !pinned.Pinned || !pinned.Used || pinned.WebController {
		t.Errorf("employee 7 = %+v, want pinned and used", pinned)
	}
	if web.Pinned || web.Used || !web.WebController {
		t.Errorf("employee 9 = %+v, want web only", web)
	}
	if pinned.LastAttendance == nil || pinned.LastAttendance.ID != 1 || pinned.LastAttendance.CheckOut != nil {
		t.Errorf("last attendance of 7 = %+v, want running #1", pinned.LastAttendance)
	}
	if web.LastAttendance != nil {
		t.Errorf("last attendance of 9 = %+v, want none", web.LastAttendance)
	}
	if w := info.EmployeeWarning(); w != "" {
		t.Errorf("unexpected warning with a pin: %q", w)
	}
}

// TestWhoAmI_PinNotLinked: a pin that matches no employee is a warning in
// whoami, which must still show the identity.
func TestWhoAmI_PinNotLinked(t *testing.T) {
	user := xmlRecords(xmlInt("id", 42) + xmlString("name", "Pat") + xmlString("login", "test@example.com") +
		xmlMany2One("employee_id", 9, "Pat"))
	xml := &attendanceWriteMock{t: t, userResp: user, employeeResp: pinEmployees(),
		attSearch: []string{emptyArrayResponse, emptyArrayResponse}}
	client := xml.client(t)
	client.SetAttendance(config.AttendanceConfig{EmployeeID: 99})

	info, err := client.WhoAmI()
	if err != nil {
		t.Fatalf("WhoAmI: %v", err)
	}
	if w := info.EmployeeWarning(); !strings.Contains(w, "employee_id = 99") {
		t.Errorf("warning = %q, want it to name employee_id = 99", w)
	}
}
