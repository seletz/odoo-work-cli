package odoo

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/seletz/odoo-work-cli/internal/apperr"
)

// toggleClient returns a client whose XML-RPC calls are answered by xml and
// whose web routes are answered by web. The web mock never changes what xml
// reports: the systray toggle "succeeds" and the records stay as scripted.
func toggleClient(t *testing.T, xml *attendanceWriteMock, web *mockOdooServer, webPassword string) *XMLRPCClient {
	t.Helper()
	xmlServer := xml.server()
	t.Cleanup(xmlServer.Close)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/xmlrpc/") {
			web.handler(w, r)
			return
		}
		resp, err := http.Post(xmlServer.URL+r.URL.Path, "text/xml", r.Body)
		if err != nil {
			t.Errorf("forwarding XML-RPC: %v", err)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		w.Header().Set("Content-Type", "text/xml")
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(server.Close)
	client, err := NewXMLRPCClient(server.URL, "testdb", "test@example.com", "api-key", webPassword, "", nil)
	if err != nil {
		t.Fatalf("creating client: %v", err)
	}
	t.Cleanup(client.Close)
	return client
}

func clockOutErr(c *XMLRPCClient) error {
	_, err := c.ClockOut()
	return err
}

func clockInErr(c *XMLRPCClient) error {
	_, err := c.ClockIn()
	return err
}

// TestClockToggle_Postcondition: a toggle without a JSON-RPC error proves
// nothing; clock in/out must read the state back (#119).
func TestClockToggle_Postcondition(t *testing.T) {
	const in = "2026-07-16 06:00:00"
	open := attRecordResponse(50, in, "", 0)
	closed := attRecordResponse(50, in, "2026-07-16 10:30:00", 4.5)

	tests := []struct {
		name      string
		attSearch []string // today and open-record queries, then re-reads
		call      func(*XMLRPCClient) error
		wantKind  apperr.Kind // "" for success
		wantMsg   string
	}{
		{"clock out, record still running", []string{emptyArrayResponse, open, open},
			clockOutErr, apperr.KindConflict, "attendance record 50 is still running"},
		{"clock out, record closed", []string{emptyArrayResponse, open, closed},
			clockOutErr, "", ""},
		{"clock in, nothing running", []string{emptyArrayResponse, emptyArrayResponse, emptyArrayResponse, emptyArrayResponse},
			clockInErr, apperr.KindConflict, "no attendance record is running"},
		{"clock in, record running", []string{emptyArrayResponse, emptyArrayResponse, emptyArrayResponse, open},
			clockInErr, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			web := &mockOdooServer{db: "testdb", login: "test@example.com", password: "web-pw"}
			client := toggleClient(t, &attendanceWriteMock{t: t, attSearch: tt.attSearch}, web, "web-pw")

			err := tt.call(client)

			if web.attCalls != 1 {
				t.Errorf("toggle calls = %d, want 1", web.attCalls)
			}
			if tt.wantKind == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("reported success for a toggle that changed nothing")
			}
			if got := apperr.KindOf(err); got != tt.wantKind {
				t.Errorf("kind = %q, want %q (%v)", got, tt.wantKind, err)
			}
			if !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("error = %q, want it to contain %q", err, tt.wantMsg)
			}
		})
	}
}

// TestClockToggle_NoWebPassword: without a web password nothing is read and
// nothing is sent to the web session (#119).
func TestClockToggle_NoWebPassword(t *testing.T) {
	tests := []struct {
		name     string
		locked   bool
		call     func(*XMLRPCClient) error
		wantKind apperr.Kind
	}{
		{"clock out, not configured", false, clockOutErr, apperr.KindConfig},
		{"clock in, not configured", false, clockInErr, apperr.KindConfig},
		{"clock out, op reference unresolved", true, clockOutErr, apperr.KindSecretsLocked},
		{"clock in, op reference unresolved", true, clockInErr, apperr.KindSecretsLocked},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			web := &mockOdooServer{db: "testdb"}
			// No attSearch: any hr.attendance request fails the test.
			client := toggleClient(t, &attendanceWriteMock{t: t}, web, "")
			if tt.locked {
				client.MarkWebPasswordUnresolved()
			}

			err := tt.call(client)

			if got := apperr.KindOf(err); got != tt.wantKind {
				t.Errorf("kind = %q, want %q (%v)", got, tt.wantKind, err)
			}
			if web.attCalls != 0 || web.logins != 0 {
				t.Errorf("web session used: %d toggles, %d logins", web.attCalls, web.logins)
			}
		})
	}
}
