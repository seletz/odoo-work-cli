package config

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// CategoryMapping is one [[mapping]] table: the project (and optionally the
// task) the hours of a worktime category are booked on by `entries import`,
// or with Skip that they are not booked. Project and task are given by ID or
// by reference (an ID, an alias or a name, resolved when importing), one form
// each.
type CategoryMapping struct {
	Category  string `toml:"category"`             // category name as in the worktime JSON, or a glob (see MatchMappings)
	ProjectID int64  `toml:"project_id,omitempty"` // Odoo project ID
	Project   string `toml:"project,omitempty"`    // project by reference instead of ProjectID
	TaskID    int64  `toml:"task_id,omitempty"`    // Odoo task ID of that project; 0 is no task
	Task      string `toml:"task,omitempty"`       // task by reference instead of TaskID
	Skip      bool   `toml:"skip,omitempty"`       // do not book the category
	// Description is the template of the booking text
	// (CheckDescriptionTemplate); empty is {text}.
	Description string `toml:"description,omitempty"`
}

// validateMappings checks the [[mapping]] tables of one file: no misspelt
// keys (a lost task_id would book without the task), a category each, valid
// IDs and no category twice. Every problem is reported.
func validateMappings(meta toml.MetaData, mappings []CategoryMapping) error {
	var problems []error
	for _, key := range meta.Undecoded() {
		if len(key) > 1 && key[0] == "mapping" {
			problems = append(problems, fmt.Errorf("unknown key %s: a mapping has category, and either project or project_id with an optional task or task_id and description, or skip = true", key))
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
		if m.Skip {
			if m.ProjectID != 0 || m.Project != "" || m.TaskID != 0 || m.Task != "" || m.Description != "" {
				problems = append(problems, fmt.Errorf("%s: skip = true books nothing: leave out project, project_id, task, task_id and description", name))
			}
			continue
		}
		if m.Description != "" {
			if err := CheckDescriptionTemplate(m.Description); err != nil {
				problems = append(problems, fmt.Errorf("%s: description: %w", name, err))
			}
		}
		switch {
		case m.ProjectID != 0 && m.Project != "":
			problems = append(problems, fmt.Errorf("%s: give the project either as project or as project_id, not both", name))
		case m.Project != "":
			if err := checkRef("project", m.Project); err != nil {
				problems = append(problems, fmt.Errorf("%s: %w", name, err))
			}
		case m.ProjectID < 0:
			problems = append(problems, fmt.Errorf("%s: project_id must be a positive ID", name))
		case m.ProjectID == 0:
			problems = append(problems, fmt.Errorf("%s: give the project as project or project_id, or set skip = true", name))
		}
		switch {
		case m.TaskID != 0 && m.Task != "":
			problems = append(problems, fmt.Errorf("%s: give the task either as task or as task_id, not both", name))
		case m.Task != "":
			if err := checkRef("task", m.Task); err != nil {
				problems = append(problems, fmt.Errorf("%s: %w", name, err))
			}
		case m.TaskID < 0:
			problems = append(problems, fmt.Errorf("%s: task_id must be a positive ID, or left out", name))
		}
	}
	return errors.Join(problems...)
}

// checkRef rejects a project or task reference that can be neither an ID,
// an alias nor a name: blank, or a number below 1 (as resolve.CheckRef,
// which this package cannot import).
func checkRef(what, ref string) error {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return fmt.Errorf("the %s must not be blank", what)
	}
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil && id <= 0 {
		return fmt.Errorf("invalid %s ID %q: must be a positive integer", what, ref)
	}
	return nil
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
