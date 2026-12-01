package config

import (
	"strings"
	"testing"
	"time"

	"github.com/seletz/odoo-work-cli/internal/apperr"
)

func TestResolveOPTimeout(t *testing.T) {
	tests := []struct {
		name, env, config string
		want              time.Duration
		wantSource        OPTimeoutSource
		wantWarning       string // substring; "" = no warning
	}{
		{"default", "", "", 5 * time.Second, OPTimeoutDefault, ""},
		{"config", "", "20s", 20 * time.Second, OPTimeoutConfig, ""},
		{"env", "2s", "", 2 * time.Second, OPTimeoutEnv, ""},
		{"env wins over config", "2s", "20s", 2 * time.Second, OPTimeoutEnv, ""},
		{"env at the maximum", "5m", "", 5 * time.Minute, OPTimeoutEnv, ""},
		{"env garbage: default", "garbage", "", 5 * time.Second, OPTimeoutDefault, `ODOO_OP_TIMEOUT="garbage"`},
		{"env garbage: config", "20", "20s", 20 * time.Second, OPTimeoutConfig, `ODOO_OP_TIMEOUT="20"`},
		{"env negative", "-1s", "", 5 * time.Second, OPTimeoutDefault, "more than 0"},
		{"env zero", "0s", "", 5 * time.Second, OPTimeoutDefault, "more than 0"},
		{"env too long", "6m", "", 5 * time.Second, OPTimeoutDefault, "at most 5m"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(OPTimeoutEnvVar, tt.env)
			got := ResolveOPTimeout(tt.config)
			if got.Value != tt.want || got.Source != tt.wantSource {
				t.Errorf("got %v from %s, want %v from %s", got.Value, got.Source, tt.want, tt.wantSource)
			}
			if tt.wantWarning == "" && got.Warning != "" {
				t.Errorf("unexpected warning %q", got.Warning)
			}
			if !strings.Contains(got.Warning, tt.wantWarning) {
				t.Errorf("warning %q lacks %q", got.Warning, tt.wantWarning)
			}
		})
	}
}

func TestLoadFromTOML_OPTimeout(t *testing.T) {
	tests := []struct {
		name, body, want string
		wantErr          string
	}{
		{"unset", `url = "x"`, "", ""},
		{"valid", `op_timeout = "20s"`, "20s", ""},
		{"maximum", `op_timeout = "5m"`, "5m", ""},
		{"empty", `op_timeout = ""`, "", "op_timeout"},
		{"no unit", `op_timeout = "20"`, "", "op_timeout"},
		{"number", `op_timeout = 20`, "", "op_timeout"},
		{"zero", `op_timeout = "0s"`, "", "more than 0"},
		{"negative", `op_timeout = "-5s"`, "", "more than 0"},
		{"too long", `op_timeout = "5m1s"`, "", "at most 5m"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := LoadFromTOML(writeConfig(t, tt.body))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.OPTimeout != tt.want {
				t.Errorf("OPTimeout = %q, want %q", cfg.OPTimeout, tt.want)
			}
		})
	}
}

func TestMerge_OPTimeout(t *testing.T) {
	tests := []struct{ base, overlay, want string }{
		{"", "20s", "20s"},
		{"20s", "", "20s"},
		{"20s", "30s", "30s"},
	}
	for _, tt := range tests {
		c := &Config{OPTimeout: tt.base}
		c.Merge(&Config{OPTimeout: tt.overlay})
		if c.OPTimeout != tt.want {
			t.Errorf("merge %q + %q = %q, want %q", tt.base, tt.overlay, c.OPTimeout, tt.want)
		}
	}
}

// The timeout of the config reaches the op call, and a locked 1Password
// names it, in the error of discovery and in the one of Check.
func TestDiscover_OPTimeout(t *testing.T) {
	const refs = "\n[op_secrets]\napi-key = \"op://v/i/k\"\n"
	tests := []struct {
		name, env, body string
		want            time.Duration
		wantInMessage   []string
	}{
		{"default", "", refs, 5 * time.Second,
			[]string{"timeout is 5s (default)", "op_timeout", "ODOO_OP_TIMEOUT"}},
		{"config", "", `op_timeout = "20s"` + refs, 20 * time.Second,
			[]string{"timeout is 20s (config)", "op_timeout", "ODOO_OP_TIMEOUT"}},
		{"env wins", "7s", `op_timeout = "20s"` + refs, 7 * time.Second,
			[]string{"timeout is 7s (env)", "ODOO_OP_TIMEOUT, which overrides op_timeout"}},
		{"invalid env", "soon", refs, 5 * time.Second,
			[]string{"timeout is 5s (default)", `ODOO_OP_TIMEOUT="soon" is ignored`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, s := range AllSecrets() {
				t.Setenv(s.EnvVar(), "")
			}
			t.Setenv(NoOPEnvVar, "")
			t.Setenv(OPTimeoutEnvVar, tt.env)
			var got time.Duration
			stubOPTimeout(t, func(timeout time.Duration, _ string) (string, error) {
				got = timeout
				return "", errOPLocked
			})
			path := writeConfig(t, tt.body)

			check := func(what string, err error) {
				t.Helper()
				if apperr.KindOf(err) != apperr.KindSecretsLocked {
					t.Fatalf("%s: err = %v, want secrets_locked", what, err)
				}
				for _, want := range tt.wantInMessage {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("%s: %q lacks %q", what, err, want)
					}
				}
			}
			_, err := DiscoverFor(path, NeedAPI)
			check("DiscoverFor", err)
			if got != tt.want {
				t.Errorf("op called with timeout %v, want %v", got, tt.want)
			}

			res, err := Inspect(path)
			if err != nil {
				t.Fatal(err)
			}
			if res.Secrets.Timeout.Value != tt.want {
				t.Errorf("report timeout = %v, want %v", res.Secrets.Timeout.Value, tt.want)
			}
			check("Check", res.Secrets.Check(NeedAPI))
		})
	}
}
