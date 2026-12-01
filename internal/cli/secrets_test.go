package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/config"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/output"
	"github.com/seletz/odoo-work-cli/internal/output/outputtest"
)

// TestCommandSecretNeeds: every command asks the setup for exactly the
// secrets it declares; clock in/out need the web session unless --at.
func TestCommandSecretNeeds(t *testing.T) {
	t.Setenv("ODOO_WORK_CLI_BACKEND", "")
	tests := []struct {
		args []string
		want config.Needs
	}{
		{[]string{"whoami", "--json"}, config.NeedAPI},
		{[]string{"day", "--json"}, config.NeedAPI},
		{[]string{"projects", "--json"}, config.NeedAPI},
		{[]string{"tasks", "--json"}, config.NeedAPI},
		{[]string{"entries", "--json"}, config.NeedAPI},
		{[]string{"timesheets", "--json"}, config.NeedAPI},
		{[]string{"fields", "project.project"}, config.NeedAPI},
		{[]string{"clock", "status", "--json"}, config.NeedAPI},
		{[]string{"clock", "list", "--json"}, config.NeedAPI},
		{[]string{"clock", "in", "--json"}, config.NeedAPI | config.NeedWeb},
		{[]string{"clock", "out", "--json"}, config.NeedAPI | config.NeedWeb},
		{[]string{"clock", "in", "--json", "--at", "2026-01-05 08:00"}, config.NeedAPI},
		{[]string{"clock", "out", "--json", "--at", "2026-01-05 17:00"}, config.NeedAPI},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			var got []config.Needs
			setup := func(_ string, n config.Needs) (*config.Config, odoo.Client, error) {
				got = append(got, n)
				return nil, nil, apperr.New(apperr.KindSecretsLocked, "locked")
			}
			code, out, _ := execute(t, setup, tt.args...)
			if code != 1 {
				t.Fatalf("exit = %d, want 1 (stub setup fails)", code)
			}
			if len(got) != 1 || got[0] != tt.want {
				t.Fatalf("setup needs = %v, want [%v]; out=%s", got, tt.want, out)
			}
		})
	}
}

// fakeOP puts an `op` on PATH that logs each call to the returned file and
// answers like a locked 1Password.
func fakeOP(t *testing.T) (calls func() int) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho call >> " + log + "\necho '[ERROR] account is not signed in' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "op"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() int {
		b, err := os.ReadFile(log)
		if err != nil {
			return 0
		}
		return strings.Count(string(b), "call")
	}
}

// preflightEnv sets the API secrets in env (pointing at a closed port, so
// a connection attempt is a network error) and writes a config whose
// login password and TOTP secret are 1Password references.
func preflightEnv(t *testing.T) string {
	t.Helper()
	t.Setenv("ODOO_WORK_CLI_BACKEND", "")
	t.Setenv(config.NoOPEnvVar, "")
	t.Setenv("ODOO_OP_TIMEOUT", "2s")
	t.Setenv("ODOO_URL", "http://127.0.0.1:1")
	t.Setenv("ODOO_DATABASE", "db")
	t.Setenv("ODOO_USERNAME", "user")
	t.Setenv("ODOO_PASSWORD", "K3Y-VALUE")
	t.Setenv("ODOO_WEB_PASSWORD", "")
	t.Setenv("ODOO_TOTP_SECRET", "")
	p := filepath.Join(t.TempDir(), "c.toml")
	body := "[op_secrets]\npassword = \"op://V/i/password\"\ntotp_secret = \"op://V/i/totp\"\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestPreflight_RealSetup runs the real setup with a locked 1Password: a
// command that needs only the API key never asks op (and goes on to
// connect); one that needs the web session fails with secrets_locked
// before connecting (#124).
func TestPreflight_RealSetup(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		noOP      bool
		wantKind  apperr.Kind
		wantCalls int
		wantMsg   string
	}{
		{name: "entries: no op call, connects", args: []string{"entries", "--json"}, wantKind: apperr.KindNetwork},
		{name: "clock out --at: no op call, connects", args: []string{"clock", "out", "--json", "--at", "2026-01-05 17:00"}, wantKind: apperr.KindNetwork},
		{name: "clock out: locked before connecting", args: []string{"clock", "out", "--json"}, wantKind: apperr.KindSecretsLocked, wantCalls: 1, wantMsg: "password"},
		{name: "clock in: locked before connecting", args: []string{"clock", "in", "--json"}, wantKind: apperr.KindSecretsLocked, wantCalls: 1},
		{name: "clock out, NO_OP: config names the variable", args: []string{"clock", "out", "--json"}, noOP: true, wantKind: apperr.KindConfig, wantMsg: "ODOO_WEB_PASSWORD"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := preflightEnv(t)
			calls := fakeOP(t)
			if tt.noOP {
				t.Setenv(config.NoOPEnvVar, "1")
			}
			code, out, _ := execute(t, defaultSetup, append([]string{"--config", cfg}, tt.args...)...)
			if code != 1 {
				t.Fatalf("exit = %d, want 1; out=%s", code, out)
			}
			if kind := errorKind(t, out); kind != tt.wantKind {
				t.Fatalf("kind = %q, want %q; out=%s", kind, tt.wantKind, out)
			}
			if got := calls(); got != tt.wantCalls {
				t.Errorf("op calls = %d, want %d", got, tt.wantCalls)
			}
			if tt.wantMsg != "" && !strings.Contains(string(out), tt.wantMsg) {
				t.Errorf("message lacks %q: %s", tt.wantMsg, out)
			}
		})
	}
}

// lockedReport is a report with the API secrets from env and a locked
// 1Password for the login password.
func lockedReport() *config.DiscoverResult {
	cfg := &config.Config{URL: "https://x", Database: "db", Username: "u", Password: "SECRETVALUE"}
	return &config.DiscoverResult{
		Files:  []string{"/tmp/c.toml"},
		Config: cfg,
		Secrets: &config.SecretReport{OP: config.OPLocked, OPMessage: "op inject: no answer within 5s",
			Timeout: config.OPTimeoutSetting{Value: 5 * time.Second, Source: config.OPTimeoutDefault},
			Secrets: []config.SecretStatus{
				{Secret: config.SecretURL, Source: config.SourceEnv, Resolved: true},
				{Secret: config.SecretDatabase, Source: config.SourceEnv, Resolved: true},
				{Secret: config.SecretUsername, Source: config.SourceEnv, Resolved: true},
				{Secret: config.SecretAPIKey, Source: config.SourceEnv, Resolved: true},
				{Secret: config.SecretPassword, Source: config.SourceOP, Problem: config.ProblemLocked},
				{Secret: config.SecretTOTP, Source: config.SourceOP, Problem: config.ProblemLocked},
			}},
	}
}

func runDoctor(t *testing.T, inspect inspectFunc, args ...string) (int, []byte, int) {
	t.Helper()
	inspections := 0
	h := hooks{
		setup: func(string, config.Needs) (*config.Config, odoo.Client, error) {
			t.Fatal("doctor must not connect")
			return nil, nil, nil
		},
		inspect: func(f string) (*config.DiscoverResult, error) {
			inspections++
			return inspect(f)
		},
	}
	var stdout, stderr bytes.Buffer
	code, _ := runHooks(append([]string{"doctor"}, args...), &stdout, &stderr, h)
	return code, stdout.Bytes(), inspections
}

func TestDoctor(t *testing.T) {
	t.Setenv("ODOO_WORK_CLI_BACKEND", "")
	report := func(string) (*config.DiscoverResult, error) { return lockedReport(), nil }

	t.Run("json report, no values", func(t *testing.T) {
		code, out, n := runDoctor(t, report, "--json")
		if code != 0 || n != 1 {
			t.Fatalf("exit %d, inspections %d: %s", code, n, out)
		}
		outputtest.AssertObject(t, output.SchemaDoctor, out)
		if bytes.Contains(out, []byte("SECRETVALUE")) {
			t.Fatalf("doctor prints a secret value: %s", out)
		}
		var d output.Doctor
		if err := json.Unmarshal(out, &d); err != nil {
			t.Fatal(err)
		}
		if d.OP.State != "locked" || !d.Ready.API || d.Ready.Web || d.Backend != "odoo" {
			t.Errorf("doctor = %+v", d)
		}
		if len(d.Secrets) != 6 || d.Secrets[4].Name != "password" || d.Secrets[4].Problem == nil || *d.Secrets[4].Problem != "locked" {
			t.Errorf("secrets = %+v", d.Secrets)
		}
	})
	t.Run("table", func(t *testing.T) {
		code, out, _ := runDoctor(t, report)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, out)
		}
		for _, want := range []string{"locked", "password", "ODOO_WEB_PASSWORD", "api", "web"} {
			if !bytes.Contains(out, []byte(want)) {
				t.Errorf("table lacks %q:\n%s", want, out)
			}
		}
		if bytes.Contains(out, []byte("SECRETVALUE")) {
			t.Fatalf("doctor prints a secret value: %s", out)
		}
	})
	t.Run("require api: ready", func(t *testing.T) {
		if code, out, _ := runDoctor(t, report, "--json", "--require", "api"); code != 0 {
			t.Fatalf("exit %d: %s", code, out)
		}
	})
	t.Run("require web: secrets_locked", func(t *testing.T) {
		code, out, _ := runDoctor(t, report, "--json", "--require", "web")
		if code != 1 || errorKind(t, out) != apperr.KindSecretsLocked {
			t.Fatalf("exit %d: %s", code, out)
		}
	})
	t.Run("require bogus: validation, no inspection", func(t *testing.T) {
		code, out, n := runDoctor(t, report, "--json", "--require", "keychain")
		if code != 1 || errorKind(t, out) != apperr.KindValidation || n != 0 {
			t.Fatalf("exit %d, inspections %d: %s", code, n, out)
		}
	})
	t.Run("fake backend: no inspection", func(t *testing.T) {
		code, out, n := runDoctor(t, report, "--json", "--backend", "fake")
		if code != 0 || n != 0 {
			t.Fatalf("exit %d, inspections %d: %s", code, n, out)
		}
		outputtest.AssertObject(t, output.SchemaDoctor, out)
		var d output.Doctor
		_ = json.Unmarshal(out, &d)
		if d.Backend != "fake" || !d.Ready.API || !d.Ready.Web {
			t.Errorf("doctor = %+v", d)
		}
	})
}

// TestDoctor_RealInspect: the default inspection with a locked 1Password
// reports it and still exits 0.
func TestDoctor_RealInspect(t *testing.T) {
	cfg := preflightEnv(t)
	calls := fakeOP(t)
	code, out, _ := execute(t, defaultSetup, "--config", cfg, "doctor", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	var d output.Doctor
	if err := json.Unmarshal(out, &d); err != nil {
		t.Fatal(err)
	}
	if d.OP.State != "locked" || !d.Ready.API || d.Ready.Web || calls() != 1 {
		t.Errorf("doctor = %+v, op calls %d", d, calls())
	}
	if bytes.Contains(out, []byte("K3Y-VALUE")) || bytes.Contains(out, []byte("127.0.0.1")) {
		t.Errorf("doctor prints values: %s", out)
	}
}

// webProbe is a stage probe whose config lacks the login password.
func webProbe(missing bool) (*stageProbe, mcpSetup) {
	p := newProbe()
	st := p.stages()
	load := st.loadConfig
	st.loadConfig = func(f string) (*config.DiscoverResult, error) {
		res, err := load(f)
		if err == nil && missing {
			for i, s := range res.Secrets.Secrets {
				if s.Secret == config.SecretPassword {
					res.Secrets.Secrets[i] = config.SecretStatus{Secret: s.Secret, Source: config.SourceNone, Problem: config.ProblemMissing}
				}
			}
		}
		return res, err
	}
	return p, st
}

// TestMCPPreflightPerCall: the server resolves the secrets once; each call
// checks what its command needs before the client stage, so clock_out
// without a login password fails with config and never logs in.
func TestMCPPreflightPerCall(t *testing.T) {
	t.Setenv("ODOO_WORK_CLI_BACKEND", "")
	p, st := webProbe(true)
	s, closeFn := newMCPServer(nil, st, false, false)
	t.Cleanup(closeFn)
	sess := &mcpSession{t: t, s: s}

	text, isErr := sess.call("clock_out", nil)
	if !isErr || errKind(t, text) != "config" || !strings.Contains(text, "ODOO_WEB_PASSWORD") {
		t.Fatalf("clock_out: %v %s", isErr, text)
	}
	if p.clientCalls != 0 {
		t.Fatalf("client stage ran %d times before the check failed", p.clientCalls)
	}
	sess.mustCall("whoami", nil, nil)
	if p.cfgCalls != 1 {
		t.Errorf("config loaded %d times, want 1", p.cfgCalls)
	}
}

// lockedProbe is a stage probe whose load reports a locked 1Password for
// the web secrets (API secrets from env) until unlocked is set.
type lockedProbe struct {
	*stageProbe
	unlocked bool
}

func newLockedProbe() (*lockedProbe, mcpSetup) {
	lp := &lockedProbe{stageProbe: newProbe()}
	st := lp.stages()
	load := st.loadConfig
	st.loadConfig = func(f string) (*config.DiscoverResult, error) {
		res, err := load(f)
		if err != nil || lp.unlocked {
			return res, err
		}
		locked := lockedReport()
		locked.Config = res.Config
		return locked, nil
	}
	return lp, st
}

// TestMCPPartialSecrets: with the API secrets in env and 1Password locked,
// read tools work without asking 1Password again; a tool that needs the
// web session reports secrets_locked and asks 1Password once per call
// until it answers, then the result is kept (#124).
func TestMCPPartialSecrets(t *testing.T) {
	t.Setenv("ODOO_WORK_CLI_BACKEND", "")
	p, st := newLockedProbe()
	s, closeFn := newMCPServer(nil, st, false, false)
	t.Cleanup(closeFn)
	sess := &mcpSession{t: t, s: s}

	sess.mustCall("whoami", nil, nil)
	sess.mustCall("whoami", nil, nil)
	if p.cfgCalls != 1 {
		t.Fatalf("loads = %d, want 1: reads must not ask 1Password again", p.cfgCalls)
	}
	text, isErr := sess.call("clock_out", nil)
	if !isErr || errKind(t, text) != "secrets_locked" || p.cfgCalls != 2 {
		t.Fatalf("clock_out locked: %v %s, loads %d", isErr, text, p.cfgCalls)
	}
	p.unlocked = true
	text, _ = sess.call("clock_out", nil)
	if errKind(t, text) == "secrets_locked" || p.cfgCalls != 3 {
		t.Fatalf("clock_out after unlock: %s, loads %d", text, p.cfgCalls)
	}
	sess.call("clock_out", nil)
	if p.cfgCalls != 3 {
		t.Errorf("loads = %d, want 3: the complete result is kept", p.cfgCalls)
	}
}

// TestMCPDoctor: doctor is a read tool; it reports the cached secrets
// without asking 1Password again, and when nothing is cached yet its load
// is kept for the next calls.
func TestMCPDoctor(t *testing.T) {
	t.Setenv("ODOO_WORK_CLI_BACKEND", "")

	t.Run("read tool", func(t *testing.T) {
		a := toolsByName(t, fakeSession(t, true))["doctor"]
		if a == nil || a["annotations"].(map[string]any)["readOnlyHint"] != true {
			t.Fatalf("doctor tool = %v", a)
		}
	})
	t.Run("after a load: cached", func(t *testing.T) {
		p, st := webProbe(false)
		s, closeFn := newMCPServer(nil, st, false, false)
		t.Cleanup(closeFn)
		sess := &mcpSession{t: t, s: s}
		sess.mustCall("whoami", nil, nil)
		var d output.Doctor
		sess.mustCall("doctor", nil, &d)
		if p.cfgCalls != 1 || !d.Ready.Web {
			t.Errorf("loads %d, doctor %+v", p.cfgCalls, d)
		}
	})
	t.Run("before a load: kept", func(t *testing.T) {
		p, st := webProbe(false)
		s, closeFn := newMCPServer(nil, st, false, false)
		t.Cleanup(closeFn)
		sess := &mcpSession{t: t, s: s}
		sess.mustCall("doctor", nil, nil)
		sess.mustCall("whoami", nil, nil)
		if p.cfgCalls != 1 {
			t.Errorf("loads %d, want 1", p.cfgCalls)
		}
	})
	t.Run("locked: reported, retried while locked", func(t *testing.T) {
		p, st := newLockedProbe()
		s, closeFn := newMCPServer(nil, st, false, false)
		t.Cleanup(closeFn)
		sess := &mcpSession{t: t, s: s}
		var d output.Doctor
		sess.mustCall("doctor", nil, &d)
		if d.OP.State != "locked" || !d.Ready.API || d.Ready.Web {
			t.Fatalf("doctor = %+v", d)
		}
		sess.mustCall("doctor", nil, &d)
		if p.cfgCalls != 2 {
			t.Errorf("loads %d, want 2: doctor asks again while locked", p.cfgCalls)
		}
	})
}
