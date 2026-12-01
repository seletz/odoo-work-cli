package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/seletz/odoo-work-cli/internal/config"
)

// No test of this package may see the developer's configuration (TestMain).
func TestIsolation(t *testing.T) {
	res, err := config.LoadFiles("")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files) != 0 {
		t.Errorf("tests discover the config files %v", res.Files)
	}
	global, err := config.DefaultConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for what, path := range map[string]string{"global config": global, "HOME": home, "working directory": cwd} {
		if !strings.HasPrefix(path, testRoot+string(filepath.Separator)) {
			t.Errorf("%s %q is outside the test directory %q", what, path, testRoot)
		}
	}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "ODOO_") {
			name, _, _ := strings.Cut(kv, "=")
			t.Errorf("%s is inherited from the developer's environment", name)
		}
	}
}
