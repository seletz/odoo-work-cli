package config

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// OPTimeoutEnvVar is the environment variable that sets the timeout of the
// op inject call; it overrides op_timeout of the config files.
const OPTimeoutEnvVar = "ODOO_OP_TIMEOUT"

// defaultOPTimeout bounds the op inject call. A locked 1Password otherwise
// blocks for about 60 s before op gives up with "authorization timeout".
const defaultOPTimeout = 5 * time.Second

// maxOPTimeout is the largest accepted timeout.
const maxOPTimeout = 5 * time.Minute

// OPTimeoutSource says where the effective timeout comes from.
type OPTimeoutSource string

// The sources, in priority order.
const (
	OPTimeoutEnv     OPTimeoutSource = "env"     // ODOO_OP_TIMEOUT
	OPTimeoutConfig  OPTimeoutSource = "config"  // op_timeout in a config file
	OPTimeoutDefault OPTimeoutSource = "default" // neither is set
)

// OPTimeoutSetting is the effective timeout of the op inject call.
type OPTimeoutSetting struct {
	Value  time.Duration
	Source OPTimeoutSource
	// Warning says why ODOO_OP_TIMEOUT is ignored; empty when it is
	// unset or valid.
	Warning string
}

// parseOPTimeout parses a timeout: a Go duration, more than 0 and at most
// maxOPTimeout.
//
// :param s: the value
// :returns: the duration, or an error saying what is wrong with it
func parseOPTimeout(s string) (time.Duration, error) {
	d, err := time.ParseDuration(s)
	switch {
	case err != nil:
		return 0, errors.New(`not a Go duration such as "20s" or "1m30s"`)
	case d <= 0:
		return 0, errors.New("the timeout must be more than 0")
	case d > maxOPTimeout:
		return 0, errors.New("the timeout must be at most 5m")
	}
	return d, nil
}

// OPTimeoutEnvWarning returns why ODOO_OP_TIMEOUT is ignored.
//
// :returns: the warning, or "" when the variable is unset or valid
func OPTimeoutEnvWarning() string {
	v := os.Getenv(OPTimeoutEnvVar)
	if v == "" {
		return ""
	}
	if _, err := parseOPTimeout(v); err != nil {
		return fmt.Sprintf("%s=%q is ignored: %v", OPTimeoutEnvVar, v, err)
	}
	return ""
}

// ResolveOPTimeout returns the effective timeout: a valid ODOO_OP_TIMEOUT,
// else configValue, else the default. An invalid ODOO_OP_TIMEOUT is
// reported in Warning.
//
// :param configValue: op_timeout of the config files (validated at load), or ""
// :returns: the setting
func ResolveOPTimeout(configValue string) OPTimeoutSetting {
	warning := OPTimeoutEnvWarning()
	if v := os.Getenv(OPTimeoutEnvVar); v != "" && warning == "" {
		d, _ := parseOPTimeout(v)
		return OPTimeoutSetting{Value: d, Source: OPTimeoutEnv}
	}
	if d, err := parseOPTimeout(configValue); err == nil {
		return OPTimeoutSetting{Value: d, Source: OPTimeoutConfig, Warning: warning}
	}
	return OPTimeoutSetting{Value: defaultOPTimeout, Source: OPTimeoutDefault, Warning: warning}
}

// Hint names the timeout and how to raise it, for secrets_locked messages.
//
// :returns: the text, or "" for the zero setting
func (t OPTimeoutSetting) Hint() string {
	if t.Value == 0 {
		return ""
	}
	how := `op_timeout in the config file (e.g. op_timeout = "30s") or ` + OPTimeoutEnvVar
	if t.Source == OPTimeoutEnv {
		how = OPTimeoutEnvVar + ", which overrides op_timeout"
	}
	hint := fmt.Sprintf("the 1Password timeout is %s (%s); if the approval needs longer, raise it with %s, at most 5m",
		t.Value, t.Source, how)
	if t.Warning != "" {
		hint += "; " + t.Warning
	}
	return hint
}
