package cli

import (
	"os"
	"strings"
	"time"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/config"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/odoo/fake"
)

const (
	backendOdoo = "odoo"
	backendFake = "fake"
)

// checkBackendFlag validates the --backend flag value.
//
// :param name: the flag value ("" when not set)
// :returns: a validation error for an unknown backend
func checkBackendFlag(name string) error {
	switch name {
	case "", backendOdoo, backendFake:
		return nil
	}
	return apperr.New(apperr.KindValidation, "unknown --backend %q: use %s or %s", name, backendOdoo, backendFake)
}

// resolveBackend returns the backend to use: the --backend flag if set,
// else ODOO_WORK_CLI_BACKEND, else odoo. An unknown env value is a config
// error.
//
// :param flag: the --backend flag value ("" when not set)
// :returns: backendOdoo or backendFake
func resolveBackend(flag string) (string, error) {
	if flag != "" {
		return flag, nil
	}
	switch v := strings.ToLower(strings.TrimSpace(os.Getenv(fake.BackendEnvVar))); v {
	case "", backendOdoo:
		return backendOdoo, nil
	case backendFake:
		return backendFake, nil
	default:
		return "", apperr.New(apperr.KindConfig, "unknown %s %q: use %s or %s",
			fake.BackendEnvVar, v, backendOdoo, backendFake)
	}
}

// loaderFor returns the config + client loader for the chosen backend.
// The fake backend discovers no config files and never calls 1Password.
func loaderFor(flag, cfgFile string, needs config.Needs, setup setupFunc) func() (*config.Config, odoo.Client, error) {
	return func() (*config.Config, odoo.Client, error) {
		backend, err := resolveBackend(flag)
		if err != nil {
			return nil, nil, err
		}
		if backend == backendFake {
			return fakeBackendSetup(cfgFile)
		}
		needs, err := attendanceNeeds(cfgFile, needs)
		if err != nil {
			return nil, nil, err
		}
		return setup(cfgFile, needs)
	}
}

// fakeBackendSetup opens the fake backend with a default config. From the
// --config file, if given, it takes the [aliases] table and nothing else
// ([[mapping]] comes through Deps.FileConfig).
func fakeBackendSetup(cfgFile string) (*config.Config, odoo.Client, error) {
	aliases, err := fakeAliases(cfgFile)
	if err != nil {
		return nil, nil, err
	}
	client, err := fake.Open(fake.StatePath(), time.Now)
	if err != nil {
		return nil, nil, err
	}
	cfg := &config.Config{URL: "fake://", Database: "fake", Username: "fake", Aliases: aliases}
	cfg.ApplyDefaults()
	return cfg, client, nil
}

// fakeAliases reads and checks [aliases] of cfgFile; "" has none.
func fakeAliases(cfgFile string) (config.Aliases, error) {
	if cfgFile == "" {
		return nil, nil
	}
	file, err := config.LoadFromTOML(cfgFile)
	if err != nil {
		return nil, apperr.Wrap(apperr.KindConfig, err)
	}
	if err := config.CheckAliases(file.Aliases); err != nil {
		return nil, apperr.Wrap(apperr.KindConfig, err)
	}
	return file.Aliases, nil
}

// attendanceNeeds adapts needs to the [attendance] pin of the config files
// (config.Needs.ForAttendance, #134). The files are read without secrets
// or 1Password; a command that does not need the web session does not
// read them here.
func attendanceNeeds(cfgFile string, needs config.Needs) (config.Needs, error) {
	if needs&config.NeedWeb == 0 {
		return needs, nil
	}
	files, err := config.LoadFiles(cfgFile)
	if err != nil {
		return needs, apperr.Wrap(apperr.KindConfig, err)
	}
	return needs.ForAttendance(files.Config.Attendance), nil
}
