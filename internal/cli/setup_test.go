package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pkgDir is the directory of this package. Tests run in a temporary one
// (TestMain), so paths into the repository start here.
var pkgDir = func() string {
	d, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	return d
}()

// testRoot holds the home, config and working directory of the test run.
var testRoot string

// TestMain isolates every test of the package from the developer's machine:
// the global config (HOME, XDG_CONFIG_HOME), the .odoo-work-cli.toml files
// found from the working directory upwards, and the ODOO_* variables.
func TestMain(m *testing.M) {
	os.Exit(runIsolated(m))
}

func runIsolated(m *testing.M) int {
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "isolating the tests:", err)
		return 1
	}
	dir, err := os.MkdirTemp("", "odoo-work-cli-test-")
	if err != nil {
		return fail(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	// Getwd reports the resolved path (macOS: /var is a link).
	if testRoot, err = filepath.EvalSymlinks(dir); err != nil {
		return fail(err)
	}
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "ODOO_") {
			if err := os.Unsetenv(name); err != nil {
				return fail(err)
			}
		}
	}
	home, work := filepath.Join(testRoot, "home"), filepath.Join(testRoot, "work")
	for _, d := range []string{home, work} {
		if err := os.Mkdir(d, 0o700); err != nil {
			return fail(err)
		}
	}
	for name, value := range map[string]string{"HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config")} {
		if err := os.Setenv(name, value); err != nil {
			return fail(err)
		}
	}
	if err := os.Chdir(work); err != nil {
		return fail(err)
	}
	return m.Run()
}
