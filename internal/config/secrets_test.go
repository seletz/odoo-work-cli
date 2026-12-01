package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/seletz/odoo-work-cli/internal/apperr"
)

func TestParseNeeds(t *testing.T) {
	tests := []struct {
		in      string
		want    Needs
		wantErr bool
	}{
		{"", NeedNone, false},
		{"none", NeedNone, false},
		{"api", NeedAPI, false},
		{"web", NeedWeb, false},
		{"api, web", NeedAPI | NeedWeb, false},
		{" web ,api ", NeedAPI | NeedWeb, false},
		{"api, web-optional", NeedAPI | NeedWebOptional, false},
		{"bogus", NeedNone, true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseNeeds(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("ParseNeeds(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestNeeds_SecretSets(t *testing.T) {
	tests := []struct {
		name         string
		needs        Needs
		wantRequired []Secret
		wantResolve  []Secret
	}{
		{"none", NeedNone, nil, nil},
		{"api", NeedAPI,
			[]Secret{SecretURL, SecretDatabase, SecretUsername, SecretAPIKey},
			[]Secret{SecretURL, SecretDatabase, SecretUsername, SecretAPIKey}},
		{"api, web optional: password resolved, not required", NeedAPI | NeedWebOptional,
			[]Secret{SecretURL, SecretDatabase, SecretUsername, SecretAPIKey},
			[]Secret{SecretURL, SecretDatabase, SecretUsername, SecretAPIKey, SecretPassword, SecretTOTP}},
		{"api and web", NeedAPI | NeedWeb,
			[]Secret{SecretURL, SecretDatabase, SecretUsername, SecretAPIKey, SecretPassword},
			[]Secret{SecretURL, SecretDatabase, SecretUsername, SecretAPIKey, SecretPassword, SecretTOTP}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.needs.Required(); !equalSecrets(got, tt.wantRequired) {
				t.Errorf("Required() = %v, want %v", got, tt.wantRequired)
			}
			if got := tt.needs.Resolve(); !equalSecrets(got, tt.wantResolve) {
				t.Errorf("Resolve() = %v, want %v", got, tt.wantResolve)
			}
		})
	}
}

func equalSecrets(a, b []Secret) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// writeConfig writes body to a config file and returns its path.
func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "c.toml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// clearEnv empties every secret env var and NO_OP for the test.
func clearEnv(t *testing.T) {
	t.Helper()
	for k := range allEnvVars {
		t.Setenv(k, "")
	}
	t.Setenv(NoOPEnvVar, "")
}

func TestDiscoverFor_ResolvesOnlyNeededSecrets(t *testing.T) {
	tests := []struct {
		name      string
		env       map[string]string
		needs     Needs
		wantCalls int
		wantKeys  []string
	}{
		{
			name:      "api: op asked only for the API secrets",
			needs:     NeedAPI,
			wantCalls: 1,
			wantKeys:  []string{"url", "database", "username", "api-key"},
		},
		{
			name: "api with the API secrets in env: op not called although password is a reference",
			env: map[string]string{
				"ODOO_URL": "https://env.example.com", "ODOO_DATABASE": "envdb",
				"ODOO_USERNAME": "env-user", "ODOO_PASSWORD": "env-api-key",
			},
			needs:     NeedAPI,
			wantCalls: 0,
		},
		{
			name: "web with the API secrets in env: op asked for password and totp",
			env: map[string]string{
				"ODOO_URL": "https://env.example.com", "ODOO_DATABASE": "envdb",
				"ODOO_USERNAME": "env-user", "ODOO_PASSWORD": "env-api-key",
			},
			needs:     NeedAPI | NeedWeb,
			wantCalls: 1,
			wantKeys:  []string{"password", "totp_secret"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			runner := &countingRunner{}
			stubOP(t, runner.run)

			result, err := DiscoverFor(writeConfig(t, opSecretsTOML), tt.needs)
			if err != nil {
				t.Fatalf("DiscoverFor: %v", err)
			}
			if got := len(runner.templates); got != tt.wantCalls {
				t.Fatalf("op inject calls = %d, want %d", got, tt.wantCalls)
			}
			if tt.wantCalls > 0 {
				tmpl := runner.templates[0]
				if lines := strings.Count(tmpl, "\n"); lines != len(tt.wantKeys) {
					t.Errorf("template has %d lines, want %d:\n%s", lines, len(tt.wantKeys), tmpl)
				}
				for _, k := range tt.wantKeys {
					if !strings.Contains(tmpl, k+"={{") {
						t.Errorf("template lacks %s:\n%s", k, tmpl)
					}
				}
			}
			if err := result.Secrets.Check(tt.needs); err != nil {
				t.Errorf("Check(%v) = %v, want nil", tt.needs, err)
			}
		})
	}
}

func TestDiscoverFor_LockedIsSecretsLocked(t *testing.T) {
	clearEnv(t)
	stubOP(t, func(string) (string, error) {
		return "", errors.Join(errors.New("op inject: no answer within 5s"), errOPLocked)
	})
	_, err := DiscoverFor(writeConfig(t, opSecretsTOML), NeedAPI)
	if apperr.KindOf(err) != apperr.KindSecretsLocked {
		t.Fatalf("kind = %q, want secrets_locked (err %v)", apperr.KindOf(err), err)
	}
}

func TestInspect(t *testing.T) {
	locked := func(string) (string, error) {
		return "", errors.Join(errors.New("op inject: no answer within 5s"), errOPLocked)
	}
	broken := func(string) (string, error) {
		return "", errors.New(`op inject: "V" isn't a vault`)
	}
	tests := []struct {
		name       string
		body       string
		env        map[string]string
		runner     opInjectRunner
		noOP       bool
		unavail    bool
		wantOP     OPState
		wantCalls  int
		want       map[Secret]SecretStatus
		wantAPI    apperr.Kind // "" = ready
		wantWeb    apperr.Kind
		wantErrMsg string // substring of the web check error
	}{
		{
			name:      "env complete: op unused",
			body:      opSecretsTOML,
			env:       allEnvVars,
			wantOP:    OPUnused,
			wantCalls: 0,
			want: map[Secret]SecretStatus{
				SecretAPIKey:   {Source: SourceEnv, Resolved: true},
				SecretPassword: {Source: SourceEnv, Resolved: true},
			},
		},
		{
			name:      "all from op",
			body:      opSecretsTOML,
			wantOP:    OPOK,
			wantCalls: 1,
			want: map[Secret]SecretStatus{
				SecretURL:    {Source: SourceOP, Resolved: true},
				SecretAPIKey: {Source: SourceOP, Resolved: true},
				SecretTOTP:   {Source: SourceOP, Resolved: true},
			},
		},
		{
			name: "op locked, API secrets in env: api ready, web locked",
			body: opSecretsTOML,
			env: map[string]string{
				"ODOO_URL": "https://env.example.com", "ODOO_DATABASE": "envdb",
				"ODOO_USERNAME": "env-user", "ODOO_PASSWORD": "env-api-key",
			},
			runner:    locked,
			wantOP:    OPLocked,
			wantCalls: 1,
			want: map[Secret]SecretStatus{
				SecretAPIKey:   {Source: SourceEnv, Resolved: true},
				SecretPassword: {Source: SourceOP, Problem: ProblemLocked},
			},
			wantWeb: apperr.KindSecretsLocked,
		},
		{
			name:      "op locked, nothing in env",
			body:      opSecretsTOML,
			runner:    locked,
			wantOP:    OPLocked,
			wantCalls: 1,
			want: map[Secret]SecretStatus{
				SecretURL: {Source: SourceOP, Problem: ProblemLocked},
			},
			wantAPI: apperr.KindSecretsLocked,
			wantWeb: apperr.KindSecretsLocked,
		},
		{
			name:       "bad reference: op error is config",
			body:       opSecretsTOML,
			runner:     broken,
			wantOP:     OPError,
			wantCalls:  1,
			want:       map[Secret]SecretStatus{SecretAPIKey: {Source: SourceOP, Problem: ProblemOPError}},
			wantAPI:    apperr.KindConfig,
			wantWeb:    apperr.KindConfig,
			wantErrMsg: "isn't a vault",
		},
		{
			// Same contract as #119: an op:// reference that cannot be
			// resolved is secrets_locked, also without the op CLI.
			name:       "op not installed",
			body:       opSecretsTOML,
			unavail:    true,
			wantOP:     OPUnavailable,
			want:       map[Secret]SecretStatus{SecretPassword: {Source: SourceOP, Problem: ProblemOPUnavailable}},
			wantAPI:    apperr.KindSecretsLocked,
			wantWeb:    apperr.KindSecretsLocked,
			wantErrMsg: "op CLI",
		},
		{
			name:   "NO_OP: references ignored, env names the variable",
			body:   opSecretsTOML,
			noOP:   true,
			wantOP: OPDisabled,
			want: map[Secret]SecretStatus{
				SecretPassword: {Source: SourceNone, Problem: ProblemMissing},
			},
			wantAPI:    apperr.KindConfig,
			wantWeb:    apperr.KindConfig,
			wantErrMsg: "ODOO_WEB_PASSWORD",
		},
		{
			name: "plain values and config fields; no password: web is config",
			body: "url = \"https://file.example.com\"\ndatabase = \"db\"\n[op_secrets]\nusername = \"plain-user\"\napi-key = \"plain-key\"\n",
			want: map[Secret]SecretStatus{
				SecretURL:      {Source: SourceConfig, Resolved: true},
				SecretUsername: {Source: SourceConfig, Resolved: true},
				SecretAPIKey:   {Source: SourceConfig, Resolved: true},
				SecretPassword: {Source: SourceNone, Problem: ProblemMissing},
				SecretTOTP:     {Source: SourceNone, Problem: ProblemMissing},
			},
			wantOP:     OPUnused,
			wantWeb:    apperr.KindConfig,
			wantErrMsg: "ODOO_WEB_PASSWORD",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			if tt.noOP {
				t.Setenv(NoOPEnvVar, "1")
			}
			calls := 0
			run := tt.runner
			if run == nil {
				run = (&countingRunner{}).run
			}
			stubOP(t, func(s string) (string, error) { calls++; return run(s) })
			if tt.unavail {
				orig := opIsAvailable
				opIsAvailable = func() bool { return false }
				t.Cleanup(func() { opIsAvailable = orig })
			}

			result, err := Inspect(writeConfig(t, tt.body))
			if err != nil {
				t.Fatalf("Inspect: %v", err)
			}
			rep := result.Secrets
			if rep.OP != tt.wantOP {
				t.Errorf("OP = %q, want %q", rep.OP, tt.wantOP)
			}
			if calls != tt.wantCalls {
				t.Errorf("op calls = %d, want %d", calls, tt.wantCalls)
			}
			for s, want := range tt.want {
				got := rep.Status(s)
				if got.Source != want.Source || got.Resolved != want.Resolved || got.Problem != want.Problem {
					t.Errorf("%s = {source %q resolved %v problem %q}, want {%q %v %q}",
						s, got.Source, got.Resolved, got.Problem, want.Source, want.Resolved, want.Problem)
				}
			}
			checkKind(t, "api", rep.Check(NeedAPI), tt.wantAPI, "")
			checkKind(t, "web", rep.Check(NeedAPI|NeedWeb), tt.wantWeb, tt.wantErrMsg)
		})
	}
}

func checkKind(t *testing.T, label string, err error, want apperr.Kind, msg string) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Errorf("%s check = %v, want ready", label, err)
		}
		return
	}
	if err == nil {
		t.Errorf("%s check ready, want %s", label, want)
		return
	}
	if got := apperr.KindOf(err); got != want {
		t.Errorf("%s check kind = %q, want %q (%v)", label, got, want, err)
	}
	if msg != "" && !strings.Contains(err.Error(), msg) {
		t.Errorf("%s check error %q lacks %q", label, err, msg)
	}
}

func TestInspect_NeverLeaksValues(t *testing.T) {
	clearEnv(t)
	t.Setenv("ODOO_WEB_PASSWORD", "s3cret-web")
	stubOP(t, (&countingRunner{}).run)
	result, err := Inspect(writeConfig(t, opSecretsTOML))
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range result.Secrets.Secrets {
		for _, v := range []string{string(st.Source), string(st.Problem), st.Message} {
			if strings.Contains(v, "s3cret-web") || strings.Contains(v, "op-") {
				t.Errorf("status of %s leaks a value: %+v", st.Secret, st)
			}
		}
	}
}
