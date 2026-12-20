package validator

import (
	"regexp"
	"slices"
)

// Validator collects every failure instead of stopping at the first one.
type Validator struct {
	Errors map[string]string // key = JSON field name, value = message
}

// New must use make: writing to a nil map panics.
func New() *Validator {
	return &Validator{Errors: make(map[string]string)}
}

func (v *Validator) Valid() bool {
	return len(v.Errors) == 0
}

// AddError keeps only the FIRST message per field.
func (v *Validator) AddError(field, message string) {
	if _, exists := v.Errors[field]; !exists {
		v.Errors[field] = message
	}
}

// Check records an error when ok is false.
// The condition says what must be TRUE: v.Check(x != "", ...) = "check that x is not empty".
func (v *Validator) Check(ok bool, field, message string) {
	if !ok {
		v.AddError(field, message)
	}
}

// ---- predicates: plain functions, testable without a Validator ----

func Matches(value string, rx *regexp.Regexp) bool {
	return rx.MatchString(value)
}

func In(value string, list ...string) bool {
	return slices.Contains(list, value)
}

func Unique(values []string) bool {
	seen := make(map[string]struct{}, len(values))
	for _, v := range values {
		if _, dup := seen[v]; dup {
			return false
		}
		seen[v] = struct{}{}
	}
	return true
}
