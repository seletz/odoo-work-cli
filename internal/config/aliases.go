package config

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Aliases maps a short name to a booking target: "PROJECT" or
// "PROJECT/TASK", both Odoo IDs. internal/resolve looks aliases up before
// it matches names.
type Aliases map[string]string

// UnmarshalTOML accepts a string target and, for a project alone, a bare
// integer.
func (a *Aliases) UnmarshalTOML(data any) error {
	m, ok := data.(map[string]any)
	if !ok {
		return fmt.Errorf("aliases: expected table, got %T", data)
	}
	result := make(Aliases, len(m))
	for name, val := range m {
		switch v := val.(type) {
		case string:
			result[name] = v
		case int64:
			result[name] = strconv.FormatInt(v, 10)
		default:
			return fmt.Errorf("aliases.%s: expected \"PROJECT\" or \"PROJECT/TASK\", got %T", name, val)
		}
	}
	*a = result
	return nil
}

// ParseAliasTarget splits an alias target into its IDs.
//
// :param target: "PROJECT" or "PROJECT/TASK"
// :returns: the project ID, the task ID (0 without a task) and an error
//
//	unless both are positive integers
func ParseAliasTarget(target string) (projectID, taskID int64, err error) {
	invalid := fmt.Errorf("invalid target %q: want \"PROJECT\" or \"PROJECT/TASK\" with numeric IDs", target)
	project, task, hasTask := strings.Cut(target, "/")
	positive := func(s string) (int64, bool) {
		n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		return n, err == nil && n > 0
	}
	projectID, ok := positive(project)
	if !ok {
		return 0, 0, invalid
	}
	if hasTask {
		if taskID, ok = positive(task); !ok {
			return 0, 0, invalid
		}
	}
	return projectID, taskID, nil
}

// CheckAliases validates the [aliases] table: names are not empty, not
// padded, not numbers (a number is always an ID) and differ by more than
// case (they are looked up ignoring case); targets parse.
//
// :param aliases: the table
// :returns: the first problem, in name order
func CheckAliases(aliases Aliases) error {
	seen := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(aliases)) {
		fail := func(format string, args ...any) error {
			return fmt.Errorf("[aliases] %q: "+format, append([]any{name}, args...)...)
		}
		if name == "" {
			return fail("the name is empty")
		}
		if name != strings.TrimSpace(name) {
			return fail("the name begins or ends with a space")
		}
		if _, err := strconv.ParseInt(name, 10, 64); err == nil {
			return fail("the name is a number, which always means an ID")
		}
		lower := strings.ToLower(name)
		if other, ok := seen[lower]; ok {
			return fail("differs from %q only in case", other)
		}
		seen[lower] = name
		if _, _, err := ParseAliasTarget(aliases[name]); err != nil {
			return fail("%v", err)
		}
	}
	return nil
}
