package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/output/outputtest"
)

// opTimeoutEnv is preflightEnv with ODOO_OP_TIMEOUT=env and op_timeout in
// the config file (left out when empty); op answers like a locked 1Password.
func opTimeoutEnv(t *testing.T, env, configured string) string {
	t.Helper()
	cfg := preflightEnv(t)
	fakeOP(t)
	t.Setenv("ODOO_OP_TIMEOUT", env)
	if configured != "" {
		body, err := os.ReadFile(cfg)
		if err != nil {
			t.Fatal(err)
		}
		body = append([]byte("op_timeout = \""+configured+"\"\n"), body...)
		if err := os.WriteFile(cfg, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return cfg
}

func TestDoctor_OPTimeout(t *testing.T) {
	tests := []struct {
		name, env, config       string
		wantValue, wantSource   string
		wantWarning, wantInLine string
	}{
		{name: "default", wantValue: "5s", wantSource: "default", wantInLine: "OP timeout: 5s (default)"},
		{name: "config", config: "20s", wantValue: "20s", wantSource: "config", wantInLine: "OP timeout: 20s (config)"},
		{name: "env wins", env: "7s", config: "20s", wantValue: "7s", wantSource: "env", wantInLine: "OP timeout: 7s (env)"},
		{name: "invalid env", env: "soon", config: "20s", wantValue: "20s", wantSource: "config",
			wantWarning: `ODOO_OP_TIMEOUT="soon" is ignored`, wantInLine: "OP timeout: 20s (config)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := opTimeoutEnv(t, tt.env, tt.config)

			code, out, stderr := execute(t, defaultSetup, "--config", cfg, "doctor", "--json")
			if code != 0 {
				t.Fatalf("exit %d: %s", code, out)
			}
			outputtest.AssertObject(t, output.SchemaDoctor, out)
			var d output.Doctor
			if err := json.Unmarshal(out, &d); err != nil {
				t.Fatal(err)
			}
			if d.OP.Timeout != tt.wantValue || d.OP.TimeoutSource != tt.wantSource {
				t.Errorf("timeout = %q from %q, want %q from %q", d.OP.Timeout, d.OP.TimeoutSource, tt.wantValue, tt.wantSource)
			}
			warning := ""
			if d.OP.TimeoutWarning != nil {
				warning = *d.OP.TimeoutWarning
			}
			if (tt.wantWarning == "") != (warning == "") || !strings.Contains(warning, tt.wantWarning) {
				t.Errorf("timeout_warning = %q, want %q", warning, tt.wantWarning)
			}
			if got := strings.Contains(stderr, "Warning: ODOO_OP_TIMEOUT"); got != (tt.wantWarning != "") {
				t.Errorf("stderr = %q", stderr)
			}

			_, table, _ := execute(t, defaultSetup, "--config", cfg, "doctor")
			for _, want := range []string{tt.wantInLine, tt.wantWarning} {
				if !bytes.Contains(table, []byte(want)) {
					t.Errorf("table lacks %q:\n%s", want, table)
				}
			}
		})
	}
}

func TestDoctor_OPTimeoutFake(t *testing.T) {
	t.Setenv("ODOO_OP_TIMEOUT", "")
	code, out, _ := execute(t, defaultSetup, "--backend", "fake", "doctor", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	outputtest.AssertObject(t, output.SchemaDoctor, out)
}

// A command that fails on a locked 1Password names the timeout, and an
// invalid ODOO_OP_TIMEOUT is warned about on stderr, not into the JSON.
func TestOPTimeout_CommandMessageAndWarning(t *testing.T) {
	tests := []struct {
		name, env   string
		args        []string
		wantMessage string
		wantWarning bool
	}{
		{name: "config timeout", args: []string{"clock", "out", "--json"}, wantMessage: "timeout is 20s (config)"},
		{name: "invalid env", env: "-1s", args: []string{"clock", "out", "--json"},
			wantMessage: "timeout is 20s (config)", wantWarning: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := opTimeoutEnv(t, tt.env, "20s")
			code, out, stderr := execute(t, defaultSetup, append([]string{"--config", cfg}, tt.args...)...)
			if code != 1 || errorKind(t, out) != apperr.KindSecretsLocked {
				t.Fatalf("exit %d: %s", code, out)
			}
			if !bytes.Contains(out, []byte(tt.wantMessage)) {
				t.Errorf("output lacks %q: %s", tt.wantMessage, out)
			}
			if got := strings.Contains(stderr, "Warning: ODOO_OP_TIMEOUT"); got != tt.wantWarning {
				t.Errorf("stderr = %q", stderr)
			}
		})
	}
}

// The MCP server resolves with the configured timeout: its tools and
// doctor name it.
func TestMCP_OPTimeout(t *testing.T) {
	cfg := opTimeoutEnv(t, "", "20s")
	s, closeFn := newMCPServer([]string{"--config=" + cfg}, mcpStages, false, false)
	t.Cleanup(closeFn)
	sess := &mcpSession{t: t, s: s}

	text, isErr := sess.call("clock_out", nil)
	if !isErr || errKind(t, text) != "secrets_locked" || !strings.Contains(text, "timeout is 20s (config)") {
		t.Fatalf("clock_out: isError %v: %s", isErr, text)
	}
	text, isErr = sess.call("doctor", nil)
	var d output.Doctor
	if err := json.Unmarshal([]byte(text), &d); err != nil || isErr {
		t.Fatalf("doctor: isError %v, %v: %s", isErr, err, text)
	}
	if d.OP.Timeout != "20s" || d.OP.TimeoutSource != "config" {
		t.Errorf("doctor op = %+v", d.OP)
	}
}
