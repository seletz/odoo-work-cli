package config

import (
	"os"
	"path/filepath"
	"testing"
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
			opInject = func(string) (string, error) { return "password=resolved\n", nil }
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
