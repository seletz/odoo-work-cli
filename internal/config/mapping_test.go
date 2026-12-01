package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeMappingConfig(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadFromTOML_Mapping(t *testing.T) {
	p := writeMappingConfig(t, filepath.Join(t.TempDir(), "c.toml"), `
[[mapping]]
category = "Category A"
project_id = 131
task_id = 982

[[mapping]]
category = "Category B"
project_id = 7
`)
	cfg, err := LoadFromTOML(p)
	if err != nil {
		t.Fatal(err)
	}
	want := []CategoryMapping{{Category: "Category A", ProjectID: 131, TaskID: 982}, {Category: "Category B", ProjectID: 7}}
	if !reflect.DeepEqual(cfg.Mapping, want) {
		t.Errorf("mapping = %+v, want %+v", cfg.Mapping, want)
	}
}

func TestLoadFromTOML_MappingByReference(t *testing.T) {
	p := writeMappingConfig(t, filepath.Join(t.TempDir(), "c.toml"), `
[[mapping]]
category = "Category A"
project = "standup"

[[mapping]]
category = "Category B"
project = "Portal"
task = "Code review"

[[mapping]]
category = "Category C"
project_id = 7
task = "Support"
`)
	cfg, err := LoadFromTOML(p)
	if err != nil {
		t.Fatal(err)
	}
	want := []CategoryMapping{
		{Category: "Category A", Project: "standup"},
		{Category: "Category B", Project: "Portal", Task: "Code review"},
		{Category: "Category C", ProjectID: 7, Task: "Support"},
	}
	if !reflect.DeepEqual(cfg.Mapping, want) {
		t.Errorf("mapping = %+v, want %+v", cfg.Mapping, want)
	}
}

func TestLoadFromTOML_MappingErrors(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []string
	}{
		{"duplicate category", "[[mapping]]\ncategory=\"A\"\nproject_id=1\n[[mapping]]\ncategory=\"A\"\nproject_id=2\n", []string{`mapping 2: category "A" is mapped twice`}},
		{"no category", "[[mapping]]\nproject_id=1\n", []string{"mapping 1: category is missing"}},
		{"blank category", "[[mapping]]\ncategory=\"  \"\nproject_id=1\n", []string{"mapping 1: category is missing"}},
		{"no project", "[[mapping]]\ncategory=\"A\"\n", []string{`mapping 1 ("A"): give the project as project or project_id`}},
		{"project twice", "[[mapping]]\ncategory=\"A\"\nproject_id=1\nproject=\"x\"\n", []string{`mapping 1 ("A"): give the project either as project or as project_id, not both`}},
		{"task twice", "[[mapping]]\ncategory=\"A\"\nproject=\"x\"\ntask_id=2\ntask=\"y\"\n", []string{"give the task either as task or as task_id, not both"}},
		{"blank project", "[[mapping]]\ncategory=\"A\"\nproject=\" \"\n", []string{"project must not be blank"}},
		{"blank task", "[[mapping]]\ncategory=\"A\"\nproject=\"x\"\ntask=\"  \"\n", []string{"task must not be blank"}},
		{"zero project number", "[[mapping]]\ncategory=\"A\"\nproject=\"0\"\n", []string{`invalid project ID "0"`}},
		{"negative project", "[[mapping]]\ncategory=\"A\"\nproject_id=-3\n", []string{"project_id must be a positive ID"}},
		{"negative task", "[[mapping]]\ncategory=\"A\"\nproject_id=1\ntask_id=-1\n", []string{"task_id must be a positive ID"}},
		{"misspelt key", "[[mapping]]\ncategory=\"A\"\nproject_id=1\ntaks=5\n", []string{"unknown key mapping.taks"}},
		{"skip with project", "[[mapping]]\ncategory=\"A\"\nskip=true\nproject_id=1\n", []string{`mapping 1 ("A"): skip = true books nothing: leave out project, project_id, task, task_id and description`}},
		{"skip with task name", "[[mapping]]\ncategory=\"A\"\nskip=true\ntask=\"x\"\n", []string{"skip = true books nothing"}},
		{"skip false without project", "[[mapping]]\ncategory=\"A\"\nskip=false\n", []string{"give the project as project or project_id, or set skip = true"}},
		{"unknown placeholder", "[[mapping]]\ncategory=\"A\"\nproject_id=1\ndescription=\"{title}\"\n", []string{`mapping 1 ("A"): description: unknown placeholder "{title}"`}},
		{"section without placeholder", "[[mapping]]\ncategory=\"A\"\nproject_id=1\ndescription=\"[x]\"\n", []string{`description: the section "[x]" has no placeholder`}},
		{"blank description", "[[mapping]]\ncategory=\"A\"\nproject_id=1\ndescription=\" \"\n", []string{"description: the template must not be blank"}},
		{"skip with description", "[[mapping]]\ncategory=\"A\"\nskip=true\ndescription=\"x\"\n", []string{"skip = true books nothing"}},
		{"every problem", "[[mapping]]\ncategory=\"A\"\n[[mapping]]\nproject_id=1\n", []string{"mapping 1", "mapping 2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := writeMappingConfig(t, filepath.Join(t.TempDir(), "c.toml"), tt.body)
			_, err := LoadFromTOML(p)
			if err == nil {
				t.Fatal("no error")
			}
			for _, want := range append(tt.want, p) {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q lacks %q", err, want)
				}
			}
		})
	}
}

func TestMerge_MappingByCategory(t *testing.T) {
	base := &Config{Mapping: []CategoryMapping{{Category: "A", ProjectID: 1, TaskID: 2}, {Category: "B", ProjectID: 3}}}
	base.Merge(&Config{Mapping: []CategoryMapping{{Category: "C", ProjectID: 9}, {Category: "A", ProjectID: 4}}})
	want := []CategoryMapping{{Category: "A", ProjectID: 4}, {Category: "B", ProjectID: 3}, {Category: "C", ProjectID: 9}}
	if !reflect.DeepEqual(base.Mapping, want) {
		t.Errorf("mapping = %+v, want %+v", base.Mapping, want)
	}
}

// LoadFiles reads the config files only: no environment and no op.
func TestLoadFiles_NoSecretsNoEnv(t *testing.T) {
	t.Setenv("ODOO_URL", "https://env.example.com")
	p := writeMappingConfig(t, filepath.Join(t.TempDir(), "c.toml"),
		"[op_secrets]\napi-key=\"op://v/i/f\"\n[[mapping]]\ncategory=\"A\"\nproject_id=1\n")
	res, err := LoadFiles(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Config.Mapping) != 1 || res.Config.URL != "" || res.Config.Password != "" {
		t.Errorf("config = %+v", res.Config)
	}
	if !reflect.DeepEqual(res.Files, []string{p}) {
		t.Errorf("files = %v", res.Files)
	}
}

func TestLoadFromTOML_MappingSkip(t *testing.T) {
	p := writeMappingConfig(t, filepath.Join(t.TempDir(), "c.toml"), "[[mapping]]\ncategory = \"~/tmp/*/scratch-?\"\nskip = true\n")
	cfg, err := LoadFromTOML(p)
	if err != nil {
		t.Fatal(err)
	}
	if want := []CategoryMapping{{Category: "~/tmp/*/scratch-?", Skip: true}}; !reflect.DeepEqual(cfg.Mapping, want) {
		t.Errorf("mapping = %+v, want %+v", cfg.Mapping, want)
	}
}
