package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestDiscover_WebPasswordUnresolved: an op:// web password that is dropped
// because op is not available is remembered, so clock in/out can report
// secrets_locked instead of "not configured" (#119).
func TestDiscover_WebPasswordUnresolved(t *testing.T) {
	const ref = "[op_secrets]\npassword = \"op://vault/item/password\"\n"
	tests := []struct {
		name  string
		toml  string
		env   map[string]string
		avail bool
		want  bool
	}{
		{name: "op not available", toml: ref, want: true},
		{name: "no web password reference", toml: "url = \"https://odoo.example.com\"\n"},
		{name: "env sets the web password", toml: ref, env: map[string]string{"ODOO_WEB_PASSWORD": "x"}},
		{name: "1Password disabled on purpose", toml: ref, env: map[string]string{NoOPEnvVar: "1"}},
		{name: "op resolves it", toml: ref, avail: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range []string{"ODOO_URL", "ODOO_DATABASE", "ODOO_USERNAME", "ODOO_PASSWORD", "ODOO_WEB_PASSWORD", "ODOO_TOTP_SECRET", NoOPEnvVar} {
				t.Setenv(k, tt.env[k])
			}
			origRun, origAvail := opInject, opIsAvailable
			opInject = func(time.Duration, string) (string, error) { return "password=resolved\n", nil }
			opIsAvailable = func() bool { return tt.avail }
			t.Cleanup(func() { opInject, opIsAvailable = origRun, origAvail })
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(tt.toml), 0o600); err != nil {
				t.Fatal(err)
			}

			result, err := Discover(path)
			if err != nil {
				t.Fatalf("Discover: %v", err)
			}
			if got := result.Config.WebPasswordUnresolved; got != tt.want {
				t.Errorf("WebPasswordUnresolved = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestWebPasswordUnresolved_FromReport: the flag is derived from the
// secret report, so it matches what Check and doctor say (#124): set when
// the password was requested as an op:// reference and 1Password did not
// deliver it, never for a reference the command did not request.
func TestWebPasswordUnresolved_FromReport(t *testing.T) {
	const ref = "[op_secrets]\npassword = \"op://vault/item/password\"\n"
	locked := func(string) (string, error) {
		return "", errOPLocked
	}
	tests := []struct {
		name    string
		needs   Needs
		inspect bool
		inject  func(string) (string, error)
		avail   bool
		want    bool
	}{
		{name: "web, 1Password locked (inspect)", inspect: true, inject: locked, avail: true, want: true},
		{name: "web-optional, op not available", needs: NeedAPI | NeedWebOptional, want: true},
		{name: "api only: not requested", needs: NeedAPI, want: false},
		{name: "api only, op available: not requested", needs: NeedAPI, avail: true, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range []string{"ODOO_URL", "ODOO_DATABASE", "ODOO_USERNAME", "ODOO_PASSWORD", "ODOO_WEB_PASSWORD", "ODOO_TOTP_SECRET", NoOPEnvVar} {
				t.Setenv(k, "")
			}
			origRun, origAvail := opInject, opIsAvailable
			opInject = func(_ time.Duration, tmpl string) (string, error) {
				if tt.inject != nil {
					return tt.inject(tmpl)
				}
				return "password=resolved\n", nil
			}
			opIsAvailable = func() bool { return tt.avail }
			t.Cleanup(func() { opInject, opIsAvailable = origRun, origAvail })
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(ref), 0o600); err != nil {
				t.Fatal(err)
			}

			var result *DiscoverResult
			var err error
			if tt.inspect {
				result, err = Inspect(path)
			} else {
				result, err = DiscoverFor(path, tt.needs)
			}
			if err != nil {
				t.Fatalf("discover: %v", err)
			}
			if got := result.Config.WebPasswordUnresolved; got != tt.want {
				t.Errorf("WebPasswordUnresolved = %v, want %v (report: %+v)", got, tt.want, result.Secrets.Status(SecretPassword))
			}
		})
	}
}
