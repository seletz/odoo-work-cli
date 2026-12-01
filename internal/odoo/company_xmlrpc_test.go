package odoo

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Projects and tasks carry the ID of their company, from the company_id
// that is read anyway, so ambiguous names can be told apart.
func TestListProjectsAndTasks_CompanyID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/xml")
		if strings.HasSuffix(r.URL.Path, "/common") {
			_, _ = fmt.Fprint(w, authenticateResponse)
			return
		}
		_, _ = fmt.Fprint(w, userRecordResponse) // id 42, company_id [1, "ACME Corp"]
	}))
	defer server.Close()

	client, err := NewXMLRPCClient(server.URL, "db", "test@example.com", "key", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	projects, err := client.ListAllProjects()
	if err != nil || len(projects) != 1 || projects[0].CompanyID != 1 || projects[0].Company != "ACME Corp" {
		t.Errorf("projects = %+v, %v", projects, err)
	}
	tasks, err := client.ListAllTasks(0)
	if err != nil || len(tasks) != 1 || tasks[0].CompanyID != 1 || tasks[0].Company != "ACME Corp" {
		t.Errorf("tasks = %+v, %v", tasks, err)
	}
}
