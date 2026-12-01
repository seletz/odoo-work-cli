package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// CategoryMapping is one [[mapping]] table: the project (and optionally the
// task) the hours of a worktime category are booked on by `entries import`.
type CategoryMapping struct {
	Category  string `toml:"category"`          // category name, exactly as in the worktime JSON
	ProjectID int64  `toml:"project_id"`        // Odoo project ID
	TaskID    int64  `toml:"task_id,omitempty"` // Odoo task ID of that project; 0 is no task
}

// validateMappings checks the [[mapping]] tables of one file: no misspelt
// keys (a lost task_id would book without the task), a category each, valid
// IDs and no category twice. Every problem is reported.
func validateMappings(meta toml.MetaData, mappings []CategoryMapping) error {
	var problems []error
	for _, key := range meta.Undecoded() {
		if len(key) > 1 && key[0] == "mapping" {
			problems = append(problems, fmt.Errorf("unknown key %s: a mapping has category, project_id and task_id", key))
		}
	}
	seen := make(map[string]bool, len(mappings))
	for i, m := range mappings {
		name := fmt.Sprintf("mapping %d", i+1)
		if strings.TrimSpace(m.Category) == "" {
			problems = append(problems, fmt.Errorf("%s: category is missing", name))
		} else {
			if seen[m.Category] {
				problems = append(problems, fmt.Errorf("%s: category %q is mapped twice", name, m.Category))
			}
			seen[m.Category] = true
			name = fmt.Sprintf("%s (%q)", name, m.Category)
		}
		if m.ProjectID <= 0 {
			problems = append(problems, fmt.Errorf("%s: project_id must be a positive ID", name))
		}
		if m.TaskID < 0 {
			problems = append(problems, fmt.Errorf("%s: task_id must be a positive ID, or left out", name))
		}
	}
	return errors.Join(problems...)
}

// mergeMappings overlays overlay onto base by category: an overlay mapping
// replaces the base mapping of its category, new categories are appended.
func mergeMappings(base, overlay []CategoryMapping) []CategoryMapping {
	result := slices.Clone(base)
	for _, m := range overlay {
		if i := slices.IndexFunc(result, func(b CategoryMapping) bool { return b.Category == m.Category }); i >= 0 {
			result[i] = m
			continue
		}
		result = append(result, m)
	}
	return result
}
