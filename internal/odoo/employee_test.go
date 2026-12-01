package odoo

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// xmlRecords builds a search_read response from record structs.
func xmlRecords(records ...string) string {
	var b strings.Builder
	for _, r := range records {
		b.WriteString("<value><struct>" + r + "</struct></value>")
	}
	return `<?xml version="1.0"?><methodResponse><params><param><value><array><data>` +
		b.String() + `</data></array></value></param></params></methodResponse>`
}

func xmlInt(name string, v int64) string {
	return fmt.Sprintf("<member><name>%s</name><value><int>%d</int></value></member>", name, v)
}

func xmlString(name, v string) string {
	return fmt.Sprintf("<member><name>%s</name><value><string>%s</string></value></member>", name, v)
}

// xmlMany2One renders [id, name], or false for id 0.
func xmlMany2One(name string, id int64, label string) string {
	if id == 0 {
		return "<member><name>" + name + "</name><value><boolean>0</boolean></value></member>"
	}
	return fmt.Sprintf("<member><name>%s</name><value><array><data><value><int>%d</int></value><value><string>%s</string></value></data></array></value></member>", name, id, label)
}

// userWithEmployee answers the res.users read; id 0 is an empty employee_id.
func userWithEmployee(id int64) string {
	return xmlRecords(xmlInt("id", 42) + xmlMany2One("employee_id", id, "Current Company Employee"))
}

var employeeCriterionRe = regexp.MustCompile(`(?s)<string>employee_id</string>.{0,200}?<(?:int|i4|i8)>(\d+)<`)

// queriedEmployees returns the employee IDs the attendance queries filtered on.
func queriedEmployees(bodies []string) []string {
	var ids []string
	for _, b := range bodies {
		if m := employeeCriterionRe.FindStringSubmatch(b); m != nil {
			ids = append(ids, m[1])
		}
	}
	return ids
}

// TestClockToggle_EmployeeResolution: attendance is read for the employee the
// systray controller acts on, res.users.employee_id (the employee of the
// user's current company), before and after the toggle. The first employee
// of the login (7 in the mock) is only the fallback (#119).
func TestClockToggle_EmployeeResolution(t *testing.T) {
	const in = "2026-07-16 06:00:00"
	open := attRecordResponse(50, in, "", 0)
	closed := attRecordResponse(50, in, "2026-07-16 10:30:00", 4.5)
	clockOutReads := []string{emptyArrayResponse, open, closed}
	clockInReads := []string{emptyArrayResponse, emptyArrayResponse, emptyArrayResponse, open}

	tests := []struct {
		name          string
		userResp      string
		attSearch     []string
		call          func(*XMLRPCClient) error
		wantEmployee  string
		wantQueries   int // attendance queries filtered by employee
		wantFallbacks int
	}{
		{"clock out, current company", userWithEmployee(9), clockOutReads, clockOutErr, "9", 2, 0},
		{"clock in, current company", userWithEmployee(9), clockInReads, clockInErr, "9", 4, 0},
		{"clock out, empty employee_id", userWithEmployee(0), clockOutReads, clockOutErr, "7", 2, 1},
		{"clock out, no user record", "", clockOutReads, clockOutErr, "7", 2, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			xml := &attendanceWriteMock{t: t, userResp: tt.userResp, attSearch: tt.attSearch}
			web := &mockOdooServer{db: "testdb", login: "test@example.com", password: "web-pw"}
			client := toggleClient(t, xml, web, "web-pw")

			if err := tt.call(client); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			got := queriedEmployees(xml.attQueryBodies)
			want := strings.TrimSpace(strings.Repeat(tt.wantEmployee+" ", tt.wantQueries))
			if strings.Join(got, " ") != want {
				t.Errorf("attendance queried for employees %v, want %s", got, want)
			}
			if xml.employeeReads != tt.wantFallbacks {
				t.Errorf("hr.employee searches = %d, want %d", xml.employeeReads, tt.wantFallbacks)
			}
			if xml.userReads != 1 {
				t.Errorf("res.users reads = %d, want 1: resolve once per operation", xml.userReads)
			}
		})
	}
}

// TestWhoAmI_Employees: whoami lists the user's employee records, marks the
// one attendance commands use and the one the web controller uses, and warns
// when there are several or the two differ (#119).
func TestWhoAmI_Employees(t *testing.T) {
	emp := func(id int64, name, company string) string {
		return xmlInt("id", id) + xmlString("name", name) + xmlMany2One("company_id", id+100, company)
	}
	other := emp(7, "Pat (Other)", "Other GmbH")
	current := emp(9, "Pat", "Current GmbH")

	tests := []struct {
		name        string
		webEmployee int64
		linked      string
		want        []UserEmployee
		wantWarning []string // substrings; none means no warning
	}{
		{name: "one record", webEmployee: 9, linked: xmlRecords(current),
			want: []UserEmployee{{ID: 9, Name: "Pat", Company: "Current GmbH", Used: true, WebController: true}}},
		{name: "two records", webEmployee: 9, linked: xmlRecords(other, current),
			want: []UserEmployee{
				{ID: 7, Name: "Pat (Other)", Company: "Other GmbH"},
				{ID: 9, Name: "Pat", Company: "Current GmbH", Used: true, WebController: true}},
			wantWarning: []string{"2 employee records", "ID 9"}},
		{name: "no employee in the current company", webEmployee: 0, linked: xmlRecords(other),
			want:        []UserEmployee{{ID: 7, Name: "Pat (Other)", Company: "Other GmbH", Used: true}},
			wantWarning: []string{"res.users.employee_id is empty", "ID 7"}},
		{name: "web employee not in the search", webEmployee: 9, linked: emptyArrayResponse,
			want: []UserEmployee{{ID: 9, Name: "Current Company Employee", Used: true, WebController: true}}},
		{name: "no employee at all", webEmployee: 0, linked: emptyArrayResponse},
		{name: "lookup denied", webEmployee: 9, linked: aclFaultResponse,
			wantWarning: []string{"could not read the employee records"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user := xmlRecords(xmlInt("id", 42) + xmlString("name", "Pat") +
				xmlString("login", "test@example.com") +
				xmlMany2One("employee_id", tt.webEmployee, "Current Company Employee"))
			// whoami reads the newest attendance of each employee (#134).
			var last []string
			for range tt.want {
				last = append(last, emptyArrayResponse)
			}
			client := (&attendanceWriteMock{t: t, userResp: user, employeeResp: tt.linked, attSearch: last}).client(t)

			info, err := client.WhoAmI()
			if err != nil {
				t.Fatalf("WhoAmI: %v", err)
			}
			if info.Name != "Pat" {
				t.Errorf("Name = %q", info.Name)
			}
			if !slices.Equal(info.Employees, tt.want) {
				t.Errorf("Employees = %+v, want %+v", info.Employees, tt.want)
			}
			warning := info.EmployeeWarning()
			if len(tt.wantWarning) == 0 && warning != "" {
				t.Errorf("unexpected warning %q", warning)
			}
			for _, s := range tt.wantWarning {
				if !strings.Contains(warning, s) {
					t.Errorf("warning = %q, want it to contain %q", warning, s)
				}
			}
		})
	}
}
