package config

import (
	"regexp"
	"strings"
)

// IsGlob reports whether the category of the mapping is a pattern.
//
// :returns: true if it holds a * or ?
func (m CategoryMapping) IsGlob() bool { return strings.ContainsAny(m.Category, "*?") }

// matches reports whether the pattern of a glob mapping covers all of
// category: * is any run of characters, also none and also over "/", ? is
// exactly one character, and everything else is itself.
func (m CategoryMapping) matches(category string) bool {
	expr := regexp.QuoteMeta(m.Category)
	expr = strings.NewReplacer(`\*`, ".*", `\?`, ".").Replace(expr)
	return regexp.MustCompile(`(?s)^` + expr + `$`).MatchString(category)
}

// MatchMappings returns the mappings that apply to a category: the one named
// exactly so, else every glob that matches it. Several mean the category is
// ambiguous.
//
// :param mappings: the [[mapping]] tables of the configuration
// :param category: a category of the worktime
// :returns: the matching mappings, in configuration order; none if unmapped
func MatchMappings(mappings []CategoryMapping, category string) []CategoryMapping {
	var globs []CategoryMapping
	for _, m := range mappings {
		if m.Category == category {
			return []CategoryMapping{m}
		}
		if m.IsGlob() && m.matches(category) {
			globs = append(globs, m)
		}
	}
	return globs
}
