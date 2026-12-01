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

// CheckDescriptionTemplate rejects a blank template, a placeholder that is
// no field of DescriptionFields and a brace outside a placeholder.
//
// :param template: the template
// :returns: an error naming every unknown placeholder
func CheckDescriptionTemplate(template string) error {
	if strings.TrimSpace(template) == "" {
		return errors.New("the template must not be blank")
	}
	known := DescriptionFields{}.values()
	var unknown []string
	for _, p := range placeholder.FindAllString(template, -1) {
		if _, ok := known[p]; !ok && !slices.Contains(unknown, strconv.Quote(p)) {
			unknown = append(unknown, strconv.Quote(p))
		}
	}
	if len(unknown) > 0 {
		noun := "placeholder"
		if len(unknown) > 1 {
			noun = "placeholders"
		}
		return fmt.Errorf("unknown %s %s: use %s", noun, strings.Join(unknown, ", "), templateFields)
	}
	rest := placeholder.ReplaceAllString(template, "")
	if i := strings.IndexAny(rest, "{}"); i >= 0 {
		return fmt.Errorf("unmatched %c: braces only mark the placeholders %s", rest[i], templateFields)
	}
	return nil
}

// ExpandDescription replaces the placeholders of a checked template in one
// pass, so braces in the values stay as they are.
//
// :param template: a template that passed CheckDescriptionTemplate
// :param f: the values
// :returns: the description
func ExpandDescription(template string, f DescriptionFields) string {
	values := f.values()
	return placeholder.ReplaceAllStringFunc(template, func(p string) string { return values[p] })
}
