package config

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// DescriptionFields are the values a description template of `entries
// import` can use, as {text}, {category}, {projects} and {refs}.
type DescriptionFields struct {
	// Text is the booking text of the category on that day.
	Text string
	// Category is the category name of the worktime.
	Category string
	// Projects are the total-recall projects of the day's category,
	// comma-separated.
	Projects string
	// Refs are its references (e.g. issue numbers), comma-separated.
	Refs string
}

func (f DescriptionFields) values() map[string]string {
	return map[string]string{"{text}": f.Text, "{category}": f.Category, "{projects}": f.Projects, "{refs}": f.Refs}
}

const templateFields = "{text}, {category}, {projects}, {refs}"

var placeholder = regexp.MustCompile(`\{[^{}]*\}`)

// section is a stretch of a description template: plain text, or an
// optional section, which was written in brackets. Its text has the literal
// brackets unescaped and its placeholders still in it.
type section struct {
	text     string
	optional bool
}

// parseSections splits a template at the brackets of its optional sections.
// Pairs are read from the left: [[ and ]] are literal brackets, also inside
// a section, so sections cannot be nested.
func parseSections(template string) ([]section, error) {
	var sections []section
	var text strings.Builder
	open := false
	flush := func(optional bool) {
		sections = append(sections, section{text: text.String(), optional: optional})
		text.Reset()
	}
	for i := 0; i < len(template); i++ {
		c := template[i]
		if c != '[' && c != ']' {
			text.WriteByte(c)
			continue
		}
		switch {
		case i+1 < len(template) && template[i+1] == c:
			text.WriteByte(c)
			i++
		case c == '[' && open:
			return nil, errors.New("sections cannot be nested: write [[ for a literal [")
		case c == '[':
			flush(false)
			open = true
		case !open:
			return nil, errors.New("unmatched ]: write ]] for a literal ]")
		default:
			flush(true)
			open = false
		}
	}
	if open {
		return nil, errors.New("unmatched [: write [[ for a literal [")
	}
	flush(false)
	return sections, nil
}

// CheckDescriptionTemplate rejects a blank template, a placeholder that is
// no field of DescriptionFields, a brace outside a placeholder, an optional
// section [...] without a placeholder, and unbalanced or nested brackets
// ([[ and ]] are literal ones).
//
// :param template: the template
// :returns: the first kind of problem; every unknown placeholder is named
func CheckDescriptionTemplate(template string) error {
	if strings.TrimSpace(template) == "" {
		return errors.New("the template must not be blank")
	}
	sections, err := parseSections(template)
	if err != nil {
		return err
	}
	known := DescriptionFields{}.values()
	var unknown []string
	for _, s := range sections {
		for _, p := range placeholder.FindAllString(s.text, -1) {
			if _, ok := known[p]; !ok && !slices.Contains(unknown, strconv.Quote(p)) {
				unknown = append(unknown, strconv.Quote(p))
			}
		}
	}
	if len(unknown) > 0 {
		noun := "placeholder"
		if len(unknown) > 1 {
			noun = "placeholders"
		}
		return fmt.Errorf("unknown %s %s: use %s", noun, strings.Join(unknown, ", "), templateFields)
	}
	for _, s := range sections {
		rest := placeholder.ReplaceAllString(s.text, "")
		if i := strings.IndexAny(rest, "{}"); i >= 0 {
			return fmt.Errorf("unmatched %c: braces only mark the placeholders %s", rest[i], templateFields)
		}
	}
	for _, s := range sections {
		if s.optional && !placeholder.MatchString(s.text) {
			return fmt.Errorf("the section %q has no placeholder: write [[ and ]] for literal brackets", "["+s.text+"]")
		}
	}
	return nil
}

// ExpandDescription fills a checked template: it replaces the placeholders
// in one pass, so braces and brackets in the values stay as they are, drops
// every optional section in which a placeholder has a blank value, and
// trims space around the result.
//
// :param template: a template that passed CheckDescriptionTemplate
// :param f: the values
// :returns: the description, empty for a template that does not parse
func ExpandDescription(template string, f DescriptionFields) string {
	sections, err := parseSections(template)
	if err != nil {
		return ""
	}
	values := f.values()
	var out strings.Builder
	for _, s := range sections {
		empty := false
		text := placeholder.ReplaceAllStringFunc(s.text, func(p string) string {
			empty = empty || strings.TrimSpace(values[p]) == ""
			return values[p]
		})
		if !s.optional || !empty {
			out.WriteString(text)
		}
	}
	return strings.TrimSpace(out.String())
}
