package cli

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/seletz/odoo-work-cli/internal/apperr"
)

const loginOKResponse = `<?xml version="1.0"?>
<methodResponse><params><param><value><int>2</int></value></param></params></methodResponse>`

// loginOnlyConfig writes a config for an Odoo that accepts the XML-RPC
// login and fails the test on any other request.
func loginOnlyConfig(t *testing.T, extra string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/xmlrpc/2/common" {
			t.Errorf("request after the missing web password: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/xml")
		_, _ = io.WriteString(w, loginOKResponse)
	}))
	t.Cleanup(server.Close)
	for _, k := range []string{"ODOO_URL", "ODOO_DATABASE", "ODOO_USERNAME", "ODOO_WEB_PASSWORD", "ODOO_TOTP_SECRET", "ODOO_WORK_CLI_NO_OP", "ODOO_WORK_CLI_BACKEND"} {
		t.Setenv(k, "")
	}
	t.Setenv("ODOO_PASSWORD", "api-key")
	t.Setenv("PATH", t.TempDir()) // no op CLI
	path := filepath.Join(t.TempDir(), "config.toml")
	toml := fmt.Sprintf("url = %q\ndatabase = \"db\"\nusername = \"user@example.com\"\n%s", server.URL, extra)
	if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestClockWithoutWebPassword: clock in/out without a web password fail with
// a typed error and exit 1, from the CLI and the MCP tools alike (#119).
func TestClockWithoutWebPassword(t *testing.T) {
	tests := []struct {
		name  string
		extra string
		want  apperr.Kind
	}{
		{"not configured", "", apperr.KindConfig},
		{"op reference unresolved", "[op_secrets]\npassword = \"op://vault/item/password\"\n", apperr.KindSecretsLocked},
	}
	for _, tt := range tests {
		for _, action := range []string{"in", "out"} {
			t.Run(tt.name+"/clock "+action, func(t *testing.T) {
				cfg := loginOnlyConfig(t, tt.extra)

				var stdout bytes.Buffer
				code := Run([]string{"--config", cfg, "clock", action, "--json"}, &stdout, io.Discard)
				if code != 1 {
					t.Errorf("exit code = %d, want 1", code)
				}
				if got := errKind(t, stdout.String()); got != string(tt.want) {
					t.Errorf("CLI kind = %q, want %q: %s", got, tt.want, stdout.String())
				}

				s, closeFn := newMCPServer([]string{"--config=" + cfg}, mcpStages, false, false)
				t.Cleanup(closeFn)
				text, isErr := (&mcpSession{t: t, s: s}).call("clock_"+action, map[string]any{})
				if !isErr {
					t.Fatalf("MCP clock_%s succeeded: %s", action, text)
				}
				if got := errKind(t, text); got != string(tt.want) {
					t.Errorf("MCP kind = %q, want %q: %s", got, tt.want, text)
				}
			})
		}
	}
}
