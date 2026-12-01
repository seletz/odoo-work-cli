package config

import (
	"fmt"
	"strings"

	"github.com/seletz/odoo-work-cli/internal/apperr"
)

// Secret names one value the CLI needs to reach Odoo. The name is the key
// of the value in [op_secrets].
type Secret string

// The secrets, named like their [op_secrets] keys.
const (
	SecretURL      Secret = "url"
	SecretDatabase Secret = "database"
	SecretUsername Secret = "username"
	SecretAPIKey   Secret = "api-key"
	SecretPassword Secret = "password"
	SecretTOTP     Secret = "totp_secret"
)

// AllSecrets returns every secret in display order.
//
// :returns: the secrets
func AllSecrets() []Secret {
	return []Secret{SecretURL, SecretDatabase, SecretUsername, SecretAPIKey, SecretPassword, SecretTOTP}
}

// EnvVar returns the environment variable that sets s.
//
// :returns: the variable name
func (s Secret) EnvVar() string {
	switch s {
	case SecretURL:
		return "ODOO_URL"
	case SecretDatabase:
		return "ODOO_DATABASE"
	case SecretUsername:
		return "ODOO_USERNAME"
	case SecretAPIKey:
		return "ODOO_PASSWORD"
	case SecretPassword:
		return "ODOO_WEB_PASSWORD"
	case SecretTOTP:
		return "ODOO_TOTP_SECRET"
	}
	return ""
}

// field returns the Config field that holds s.
func (s Secret) field(c *Config) *string {
	switch s {
	case SecretURL:
		return &c.URL
	case SecretDatabase:
		return &c.Database
	case SecretUsername:
		return &c.Username
	case SecretAPIKey:
		return &c.Password
	case SecretPassword:
		return &c.WebPassword
	case SecretTOTP:
		return &c.TOTPSecret
	}
	return nil
}

// ref returns the [op_secrets] field of s.
func (s Secret) ref(o *OPSecrets) *string {
	switch s {
	case SecretURL:
		return &o.URL
	case SecretDatabase:
		return &o.Database
	case SecretUsername:
		return &o.Username
	case SecretAPIKey:
		return &o.APIKey
	case SecretPassword:
		return &o.Password
	case SecretTOTP:
		return &o.TOTPSecret
	}
	return nil
}

// Needs is the set of secret groups a command needs.
//
//   - NeedAPI: XML-RPC with the API key (every command that reads or
//     writes Odoo models): url, database, username, api-key.
//   - NeedWeb: the web session of the attendance systray (clock in and
//     clock out without --at): url, database, username, password, and
//     totp_secret when it is configured (accounts with 2FA).
//   - NeedWebOptional: the web secrets are resolved when configured but
//     not required (the TUI, whose clock toggle uses the web session).
type Needs uint8

// The secret groups.
const (
	NeedNone Needs = 0
	NeedAPI  Needs = 1 << 0
	NeedWeb  Needs = 1 << 1
	// NeedWebOptional resolves the web secrets without requiring them.
	NeedWebOptional Needs = 1 << 2
)

// Need names as used by ParseNeeds and the man:secrets annotation.
const (
	needNameAPI         = "api"
	needNameWeb         = "web"
	needNameWebOptional = "web-optional"
)

// ParseNeeds parses a comma separated list of "api" and "web"; "" and
// "none" are NeedNone.
//
// :param s: the list
// :returns: the needs, or an error for an unknown name
func ParseNeeds(s string) (Needs, error) {
	var n Needs
	for _, part := range strings.Split(s, ",") {
		switch strings.TrimSpace(part) {
		case "", "none":
		case needNameAPI:
			n |= NeedAPI
		case needNameWeb:
			n |= NeedWeb
		case needNameWebOptional:
			n |= NeedWebOptional
		default:
			return NeedNone, fmt.Errorf("unknown secret need %q: use api, web, web-optional or none", strings.TrimSpace(part))
		}
	}
	return n, nil
}

// String returns the needs as ParseNeeds reads them.
func (n Needs) String() string {
	var parts []string
	if n&NeedAPI != 0 {
		parts = append(parts, needNameAPI)
	}
	if n&NeedWeb != 0 {
		parts = append(parts, needNameWeb)
	}
	if n&NeedWebOptional != 0 {
		parts = append(parts, needNameWebOptional)
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

// Required returns the secrets that must have a value, in display order.
//
// :returns: the secrets
func (n Needs) Required() []Secret {
	return n.secrets(false)
}

// Resolve returns the secrets to resolve: Required plus totp_secret for
// the web session, which is optional (only accounts with 2FA need it).
//
// :returns: the secrets
func (n Needs) Resolve() []Secret {
	return n.secrets(true)
}

func (n Needs) secrets(withOptional bool) []Secret {
	var out []Secret
	for _, s := range AllSecrets() {
		if n.uses(s, withOptional) {
			out = append(out, s)
		}
	}
	return out
}

func (n Needs) uses(s Secret, withOptional bool) bool {
	switch s {
	case SecretURL, SecretDatabase, SecretUsername:
		return n != NeedNone
	case SecretAPIKey:
		return n&NeedAPI != 0
	case SecretPassword:
		return n&NeedWeb != 0 || (withOptional && n&NeedWebOptional != 0)
	case SecretTOTP:
		return withOptional && n&(NeedWeb|NeedWebOptional) != 0
	}
	return false
}

// NeededFor returns the groups that use s (with totp_secret under web).
//
// :returns: the groups
func (s Secret) NeededFor() Needs {
	var n Needs
	for _, g := range []Needs{NeedAPI, NeedWeb} {
		if g.uses(s, true) {
			n |= g
		}
	}
	return n
}

// Optional reports whether s may be missing even when its group is
// needed: totp_secret, which only accounts with 2FA need.
func (s Secret) Optional() bool { return s == SecretTOTP }

// Source says where the value of a secret came from.
type Source string

// The sources, in priority order.
const (
	SourceEnv    Source = "env"    // an environment variable
	SourceOP     Source = "op"     // an op:// reference in [op_secrets]
	SourceConfig Source = "config" // a plain value in a config file
	SourceNone   Source = "none"   // nowhere
)

// Problem says why a secret has no value.
type Problem string

// The problems.
const (
	ProblemNone          Problem = ""
	ProblemMissing       Problem = "missing"        // not configured anywhere
	ProblemLocked        Problem = "locked"         // 1Password locked or not answering
	ProblemOPError       Problem = "op_error"       // op failed otherwise (bad reference)
	ProblemOPUnavailable Problem = "op_unavailable" // an op:// reference, but no op CLI on PATH
	ProblemNotRequested  Problem = "not_requested"  // an op:// reference the command did not need
)

// OPState is the outcome of the 1Password call.
type OPState string

// The states.
const (
	OPUnused      OPState = "unused"      // no op:// reference had to be resolved
	OPOK          OPState = "ok"          // op inject resolved every reference
	OPLocked      OPState = "locked"      // locked or no answer within the op timeout
	OPError       OPState = "error"       // another op failure
	OPUnavailable OPState = "unavailable" // the op CLI is not on PATH
	OPDisabled    OPState = "disabled"    // ODOO_WORK_CLI_NO_OP is set
)

// SecretStatus is what is known about one secret. It never holds the
// value.
type SecretStatus struct {
	Secret   Secret
	Source   Source
	Resolved bool
	Problem  Problem
	// Message explains a problem (the op error); never a value.
	Message string
}

// Unreachable reports whether the secret is an op:// reference the
// command requested and 1Password could not deliver (locked, op error, or
// no op CLI): it is configured, only not available right now.
func (st SecretStatus) Unreachable() bool {
	if st.Resolved || st.Source != SourceOP {
		return false
	}
	switch st.Problem {
	case ProblemLocked, ProblemOPError, ProblemOPUnavailable:
		return true
	}
	return false
}

// SecretReport is the state of every secret after discovery.
type SecretReport struct {
	OP        OPState
	OPMessage string
	// Timeout is the timeout of the op call, also when none was made.
	Timeout OPTimeoutSetting
	Secrets []SecretStatus
}

// Status returns the status of s.
//
// :param s: the secret
// :returns: its status (SourceNone, missing if unknown)
func (r *SecretReport) Status(s Secret) SecretStatus {
	if r != nil {
		for _, st := range r.Secrets {
			if st.Secret == s {
				return st
			}
		}
	}
	return SecretStatus{Secret: s, Source: SourceNone, Problem: ProblemMissing}
}

// Check returns nil when every secret n requires has a value. Otherwise
// it fails before anything connects: secrets_locked when the secret is an
// op:// reference 1Password could not deliver (locked, or no op CLI on
// PATH), config when a secret is not configured or a reference is broken.
//
// :param n: what the command needs
// :returns: nil, or a typed error naming the secrets
func (r *SecretReport) Check(n Needs) error {
	var locked, noOP, missing []string
	for _, s := range n.Required() {
		st := r.Status(s)
		if st.Resolved {
			continue
		}
		switch st.Problem {
		case ProblemLocked:
			locked = append(locked, string(s))
		case ProblemOPUnavailable:
			noOP = append(noOP, string(s))
		case ProblemOPError:
			missing = append(missing, fmt.Sprintf("%s (1Password: %s)", s, st.Message))
		default:
			missing = append(missing, fmt.Sprintf("%s (%s, or %s in [op_secrets])", s, s.EnvVar(), s))
		}
	}
	if len(locked) > 0 {
		msg := fmt.Sprintf("1Password is locked or not reachable: unlock it and retry (needed: %s)", strings.Join(locked, ", "))
		if hint := r.Timeout.Hint(); hint != "" {
			msg += "; " + hint
		}
		return apperr.New(apperr.KindSecretsLocked, "%s", msg)
	}
	if len(noOP) > 0 {
		// The same kind as a locked 1Password (#119): the secret is in
		// 1Password, only 1Password cannot be reached.
		return apperr.New(apperr.KindSecretsLocked,
			"op:// references in [op_secrets] cannot be resolved: the 1Password CLI (op CLI) is not on PATH (needed: %s; or set %s)",
			strings.Join(noOP, ", "), envVars(noOP))
	}
	if len(missing) > 0 {
		return apperr.New(apperr.KindConfig, "missing secrets for %s: %s", n, strings.Join(missing, "; "))
	}
	return nil
}

// envVars joins the environment variables of the named secrets.
func envVars(names []string) string {
	vars := make([]string, len(names))
	for i, n := range names {
		vars[i] = Secret(n).EnvVar()
	}
	return strings.Join(vars, ", ")
}
