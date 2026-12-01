package cli

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/config"
	"github.com/seletz/odoo-work-cli/internal/manual"
	"github.com/seletz/odoo-work-cli/internal/output"
)

// doctorCMD reports which secrets can be resolved, and from where,
// without connecting to Odoo and without printing a value.
//
// It is a command of its own rather than whoami --secrets: whoami logs in
// with the API key, so it fails exactly when the report is needed, and its
// JSON is the user object. doctor needs no secret at all.
func doctorCMD(cfgFile, backend *string, inspect inspectFunc) *cobra.Command {
	var require string
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Show which secrets can be resolved, without connecting to Odoo",
		Long: `Report, for every secret the CLI may need, whether it has a value and
where it comes from: an environment variable (env), a 1Password reference in
[op_secrets] (op), a plain value in a config file (config), or nowhere (none).
Values are never printed. doctor makes no Odoo call; it asks 1Password once,
for every op:// reference not already set by an environment variable, and
reports a locked 1Password instead of failing. It also shows the timeout of
that call and where it comes from: ODOO_OP_TIMEOUT (env), op_timeout in a
config file (config), or the default of 5s (default).

Two groups of secrets exist. api (url, database, username, api-key) is what
every command that reads or writes Odoo needs: XML-RPC with the API key.
web (the login password, and totp_secret for accounts with two-factor
authentication) is what clock in and clock out without --at need: the web
session of the attendance systray. ready says whether each group is complete.

--require api|web turns the report into a check for scripts and agents: it
fails with secrets_locked (1Password locked: unlock it and retry) or config
(a secret is not configured) when the group is not ready, so the user can be
asked to unlock once, before a booking starts instead of in the middle of it.

With --backend fake no secret is needed and both groups are ready.`,
		Example: `  # Which secrets are available?
  odoo-work-cli doctor

  # Fail unless clock in/out (web session) can run, as JSON
  odoo-work-cli doctor --require web --json`,
		Annotations: map[string]string{
			manual.Group:   manual.GroupConfig,
			manual.Secrets: "none",
			manual.Output: `Backend, config files, the 1Password state and timeout, then a table of the
secrets with SECRET, ENV, SOURCE, STATUS and NEEDED FOR, and whether api
and web are ready.

With --json one report object.`,
			manual.Schemas: output.SchemaDoctor,
			manual.SeeAlso: "odoo-work-cli whoami, odoo-work-cli config, how-to/87-1password-prompts.md, " +
				"explanation/secrets.md, reference/40-configuration.md",
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := output.FormatOf(cmd)
			if err != nil {
				return err
			}
			need, err := config.ParseNeeds(require)
			if err != nil || (require != "" && need == config.NeedNone) {
				return apperr.New(apperr.KindValidation, "--require must be api or web, not %q", require)
			}
			if need&config.NeedWeb != 0 {
				need |= config.NeedAPI
			}
			report, err := doctorReport(*backend, *cfgFile, inspect)
			if err != nil {
				return err
			}
			if report.check != nil {
				if err := report.check(need); err != nil {
					return err
				}
			}
			w := cmd.OutOrStdout()
			if format.IsMachine() {
				return output.WriteObject(w, format, report.Doctor)
			}
			writeDoctorTable(w, report.Doctor)
			return nil
		},
	}
	output.AddFlags(cmd.Flags())
	cmd.Flags().StringVar(&require, "require", "", "fail unless the `GROUP` api or web is ready (secrets_locked or config)")
	return cmd
}

// doctorResult is the report plus the check behind --require.
type doctorResult struct {
	output.Doctor
	check func(config.Needs) error
}

// doctorReport builds the report: for the fake backend without reading
// any config, else from inspect.
func doctorReport(backendFlag, cfgFile string, inspect inspectFunc) (*doctorResult, error) {
	backend, err := resolveBackend(backendFlag)
	if err != nil {
		return nil, err
	}
	if backend == backendFake {
		// No config is read: only ODOO_OP_TIMEOUT or the default.
		return &doctorResult{Doctor: output.Doctor{
			Backend: backendFake, ConfigFiles: []string{}, OP: doctorOP(config.OPUnused, "", config.ResolveOPTimeout("")),
			Secrets: []output.DoctorSecret{}, Ready: output.DoctorReady{API: true, Web: true},
		}}, nil
	}
	res, err := inspect(cfgFile)
	if err != nil {
		return nil, err
	}
	rep := res.Secrets
	d := output.Doctor{
		Backend:     backendOdoo,
		ConfigFiles: append([]string{}, res.Files...),
		OP:          doctorOP(rep.OP, rep.OPMessage, rep.Timeout),
		Secrets:     []output.DoctorSecret{},
		Ready: output.DoctorReady{
			API: rep.Check(config.NeedAPI) == nil,
			Web: rep.Check(config.NeedAPI|config.NeedWeb) == nil,
		},
	}
	for _, s := range config.AllSecrets() {
		st := rep.Status(s)
		var needed []string
		for _, g := range []config.Needs{config.NeedAPI, config.NeedWeb} {
			if s.NeededFor()&g != 0 {
				needed = append(needed, g.String())
			}
		}
		d.Secrets = append(d.Secrets, output.DoctorSecret{
			Name: string(s), Env: s.EnvVar(), NeededFor: needed, Optional: s.Optional(),
			Source: string(st.Source), Resolved: st.Resolved,
			Problem: optional(string(st.Problem)), Message: optional(st.Message),
		})
	}
	return &doctorResult{Doctor: d, check: rep.Check}, nil
}

// doctorOP is the 1Password part of the report.
func doctorOP(state config.OPState, message string, timeout config.OPTimeoutSetting) output.DoctorOP {
	return output.DoctorOP{
		State: string(state), Message: optional(message),
		Timeout: timeout.Value.String(), TimeoutSource: string(timeout.Source),
		TimeoutWarning: optional(timeout.Warning),
	}
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// writeDoctorTable prints the report for humans.
func writeDoctorTable(w io.Writer, d output.Doctor) {
	files := strings.Join(d.ConfigFiles, ", ")
	if files == "" {
		files = "(none)"
	}
	op := d.OP.State
	if d.OP.Message != nil {
		op += " (" + *d.OP.Message + ")"
	}
	_, _ = fmt.Fprintf(w, "Backend:    %s\n", d.Backend)
	_, _ = fmt.Fprintf(w, "Config:     %s\n", files)
	_, _ = fmt.Fprintf(w, "1Password:  %s\n", op)
	_, _ = fmt.Fprintf(w, "OP timeout: %s (%s)\n", d.OP.Timeout, d.OP.TimeoutSource)
	if d.OP.TimeoutWarning != nil {
		_, _ = fmt.Fprintf(w, "Warning:    %s\n", *d.OP.TimeoutWarning)
	}
	if len(d.Secrets) > 0 {
		_, _ = fmt.Fprintln(w)
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "SECRET\tENV\tSOURCE\tSTATUS\tNEEDED FOR")
		for _, s := range d.Secrets {
			status := "ok"
			if !s.Resolved {
				status = "missing"
				if s.Problem != nil {
					status = strings.ReplaceAll(*s.Problem, "_", " ")
				}
				if s.Optional && (s.Problem == nil || *s.Problem == string(config.ProblemMissing)) {
					status = "not set (optional)"
				}
			}
			needed := strings.Join(s.NeededFor, ", ")
			if s.Optional {
				needed += " (2FA only)"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", s.Name, s.Env, s.Source, status, needed)
		}
		_ = tw.Flush()
	}
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintf(w, "%-43s%s\n", "Ready for api (all Odoo commands):", yesNo(d.Ready.API))
	_, _ = fmt.Fprintf(w, "%-43s%s\n", "Ready for web (clock in/out without --at):", yesNo(d.Ready.Web))
}
