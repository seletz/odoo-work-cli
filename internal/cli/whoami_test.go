package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/odoo/odootest"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/output/outputtest"
)

func TestWhoAmIListsEmployees(t *testing.T) {
	current := odoo.UserEmployee{ID: 9, Name: "Pat", Company: "Current GmbH", Used: true, WebController: true}
	other := odoo.UserEmployee{ID: 7, Name: "Pat (Other)", Company: "Other GmbH"}

	tests := []struct {
		name      string
		employees []odoo.UserEmployee
		wantLines []string
		warns     bool
	}{
		{name: "none", wantLines: []string{"Employees: none"}},
		{name: "one", employees: []odoo.UserEmployee{current},
			wantLines: []string{"Employees:", "  #9  Pat, Current GmbH [used, web]"}},
		{name: "two", employees: []odoo.UserEmployee{other, current},
			wantLines: []string{"  #7  Pat (Other), Other GmbH\n", "  #9  Pat, Current GmbH [used, web]", "Warning: 2 employee records"}, warns: true},
		{name: "fallback", employees: []odoo.UserEmployee{{ID: 7, Name: "Pat (Other)", Used: true}},
			wantLines: []string{"  #7  Pat (Other) [used]", "Warning: res.users.employee_id is empty"}, warns: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup := fakeSetup(&odootest.Fake{User: odoo.UserInfo{ID: 2, Name: "Pat", Login: "pat", Employees: tt.employees}})

			code, out, stderr := execute(t, setup, "whoami")
			if code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			for _, line := range tt.wantLines {
				if !strings.Contains(string(out), line) {
					t.Errorf("output misses %q:\n%s", line, out)
				}
			}
			if got := strings.Contains(string(out), "Warning:"); got != tt.warns {
				t.Errorf("warning printed = %v, want %v:\n%s", got, tt.warns, out)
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
			if len(user.Employees) != len(tt.employees) {
				t.Errorf("JSON employees = %+v", user.Employees)
			}
			if got := user.Warning != nil; got != tt.warns {
				t.Errorf("JSON warning = %v, want %v", user.Warning, tt.warns)
			}
		})
	}
}
