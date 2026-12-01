package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/seletz/odoo-work-cli/internal/apperr"
)

const configFileName = ".odoo-work-cli.toml"

// DefaultConfigPath returns the path to the global config file.
// Uses $XDG_CONFIG_HOME/odoo-work-cli/config.toml if set,
// otherwise ~/.config/odoo-work-cli/config.toml.
func DefaultConfigPath() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("determining home directory: %w", err)
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "odoo-work-cli", "config.toml"), nil
}

// WalkConfigFiles walks from startDir upward to the filesystem root,
// collecting .odoo-work-cli.toml files. Returns paths ordered root-most
// first (merge order: root-most has lowest priority).
func WalkConfigFiles(startDir string) ([]string, error) {
	startDir, err := filepath.Abs(startDir)
	if err != nil {
		return nil, err
	}

	var files []string
	dir := startDir
	for {
		candidate := filepath.Join(dir, configFileName)
		if _, err := os.Stat(candidate); err == nil {
			files = append(files, candidate)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	// Reverse so root-most comes first.
	slices.Reverse(files)
	return files, nil
}

// DiscoverResult holds the result of configuration discovery.
type DiscoverResult struct {
	Files   []string // config files that were loaded, in merge order
	Config  *Config
	Secrets *SecretReport // where each secret came from; never the values
}

// LoadFiles discovers and merges the config files only: environment
// variables are not read and 1Password is never called. It serves the
// settings that are no secrets, before (or without) a connection.
//
// If configFlag is non-empty, only that file is loaded (skip discovery).
// Otherwise: load global config (if exists), then walk files (root-most to
// cwd).
//
// :param configFlag: the --config value, or empty
// :returns: the merged files, or the error of the first bad one
func LoadFiles(configFlag string) (*DiscoverResult, error) {
	result := &DiscoverResult{Config: &Config{}}
	if err := loadFiles(configFlag, result); err != nil {
		return nil, err
	}
	return result, nil
}

// Discover loads configuration using file discovery and environment
// variables and resolves every secret (DiscoverFor with api and web).
//
// If configFlag is non-empty, only that file is loaded (skip discovery).
// Otherwise: load global config (if exists), walk files (root-most to cwd),
// then overlay env vars. Env vars always have highest priority.
func Discover(configFlag string) (*DiscoverResult, error) {
	return DiscoverFor(configFlag, NeedAPI|NeedWeb)
}

// DiscoverFor is Discover that asks 1Password only for the op://
// references of the secrets needs uses (Needs.Resolve) and not already set
// by env vars. A command that needs only the API key never asks for the
// login password. A failing op call is an error (secrets_locked when
// 1Password is locked); missing values are not: use Secrets.Check.
//
// :param configFlag: --config, "" for discovery
// :param needs: the secrets the caller needs
// :returns: the result, or a file or 1Password error
func DiscoverFor(configFlag string, needs Needs) (*DiscoverResult, error) {
	return discover(configFlag, needs, false)
}

// Inspect is Discover that never fails on 1Password: a locked or failing
// op call is recorded in Secrets (OP, per-secret Problem) instead. It is
// what `doctor` reports. Errors are config file errors only.
//
// :param configFlag: --config, "" for discovery
// :returns: the result
func Inspect(configFlag string) (*DiscoverResult, error) {
	return discover(configFlag, NeedAPI|NeedWeb, true)
}

func discover(configFlag string, needs Needs, tolerant bool) (*DiscoverResult, error) {
	result := &DiscoverResult{Config: &Config{}}
	if err := loadFiles(configFlag, result); err != nil {
		return nil, err
	}
	cfg := result.Config
	envCfg := LoadFromEnv()
	timeout := ResolveOPTimeout(cfg.OPTimeout)
	rep := &SecretReport{OP: OPUnused, Timeout: timeout}
	result.Secrets = rep

	// Values from config file fields, before [op_secrets] overrides them.
	fileVals := map[Secret]string{}
	for _, s := range AllSecrets() {
		fileVals[s] = *s.field(cfg)
	}

	if NoOPEnabled() {
		// ODOO_WORK_CLI_NO_OP: ignore [op_secrets] completely, plain
		// values included. Missing fields surface in Check.
		cfg.OPSecrets = nil
		rep.OP = OPDisabled
	}
	origRefs := cfg.OPSecrets
	refs := origRefs
	if refs == nil {
		refs = &OPSecrets{}
	}

	// Only the references the caller needs and env does not already set:
	// env wins anyway, so op is only called for what is really missing.
	wanted := needs.Resolve()
	pending := &OPSecrets{}
	for _, s := range wanted {
		*s.ref(pending) = *s.ref(refs)
	}
	pending = withoutEnvFields(pending, envCfg)
	hasRefs := false
	for _, s := range AllSecrets() {
		if strings.HasPrefix(*s.ref(pending), "op://") {
			hasRefs = true
		}
	}

	var opErr error
	switch {
	case hasRefs && !opIsAvailable():
		rep.OP = OPUnavailable
		applyPlain(cfg, pending)
	default:
		cfg.OPSecrets = pending
		err := resolveOPSecrets(cfg, func(tmpl string) (string, error) {
			return opInject(timeout.Value, tmpl)
		})
		cfg.OPSecrets = origRefs
		if err != nil {
			if !tolerant {
				return nil, fmt.Errorf("resolving 1Password secrets: %w", err)
			}
			opErr = err
			rep.OP, rep.OPMessage = OPError, err.Error()
			if apperr.KindOf(err) == apperr.KindSecretsLocked {
				rep.OP = OPLocked
			}
		} else if hasRefs {
			rep.OP = OPOK
		}
	}
	// Env vars always overlay last (highest priority).
	cfg.Merge(envCfg)

	isWanted := map[Secret]bool{}
	for _, s := range wanted {
		isWanted[s] = true
	}
	for _, s := range AllSecrets() {
		st := SecretStatus{Secret: s, Resolved: *s.field(cfg) != ""}
		ref := *s.ref(refs)
		if rep.OP == OPDisabled {
			ref = ""
		}
		isOPRef := strings.HasPrefix(ref, "op://")
		switch {
		case *s.field(envCfg) != "":
			st.Source = SourceEnv
		case isOPRef && isWanted[s]:
			st.Source = SourceOP
			if !st.Resolved {
				switch rep.OP {
				case OPLocked:
					st.Problem = ProblemLocked
				case OPError:
					st.Problem, st.Message = ProblemOPError, opErrMessage(opErr)
				case OPUnavailable:
					st.Problem = ProblemOPUnavailable
				}
			}
		case ref != "" && !isOPRef:
			st.Source = SourceConfig
		case fileVals[s] != "":
			st.Source = SourceConfig
		case isOPRef:
			st.Source, st.Problem = SourceOP, ProblemNotRequested
		default:
			st.Source, st.Problem = SourceNone, ProblemMissing
		}
		if st.Resolved && st.Problem != ProblemNone {
			st.Problem = ProblemNone
		}
		rep.Secrets = append(rep.Secrets, st)
	}
	// One mechanism (#119, #124): the client's guard for the web session
	// follows the report, so it agrees with Check and doctor.
	cfg.WebPasswordUnresolved = rep.Status(SecretPassword).Unreachable()
	return result, nil
}

// opErrMessage is the op error without the "op inject:" noise; it never
// holds a resolved value (op failed, nothing was resolved).
func opErrMessage(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if i := strings.LastIndex(msg, "op inject: "); i >= 0 {
		msg = msg[i+len("op inject: "):]
	}
	return msg
}

// applyPlain applies the plain values (without op://) of s to cfg; they
// need no op CLI.
func applyPlain(cfg *Config, s *OPSecrets) {
	for _, sec := range AllSecrets() {
		if v := *sec.ref(s); v != "" && !strings.HasPrefix(v, "op://") {
			*sec.field(cfg) = v
		}
	}
}

// loadFiles merges the config files into result: only configFlag if set,
// else the global file and every .odoo-work-cli.toml from the root down.
func loadFiles(configFlag string, result *DiscoverResult) error {
	if configFlag != "" {
		fileCfg, err := LoadFromTOML(configFlag)
		if err != nil {
			return err
		}
		result.Config.Merge(fileCfg)
		result.Files = append(result.Files, configFlag)
		return nil
	}
	// Global config.
	globalPath, err := DefaultConfigPath()
	if err != nil {
		return err
	}
	if _, statErr := os.Stat(globalPath); statErr == nil {
		fileCfg, err := LoadFromTOML(globalPath)
		if err != nil {
			return err
		}
		result.Config.Merge(fileCfg)
		result.Files = append(result.Files, globalPath)
	}

	// Walk config files.
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("getting working directory: %w", err)
	}
	walkFiles, err := WalkConfigFiles(cwd)
	if err != nil {
		return err
	}
	for _, f := range walkFiles {
		fileCfg, err := LoadFromTOML(f)
		if err != nil {
			return err
		}
		result.Config.Merge(fileCfg)
		result.Files = append(result.Files, f)
	}
	return nil
}
