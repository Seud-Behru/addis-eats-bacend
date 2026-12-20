package validator

import "fmt"

// Error carries field-level detail. Any layer (even internal/) can return it
// without importing net/http. handleError turns it into a 422.
type Error struct {
	Fields map[string]string
}

// Pointer receiver: you must return &validator.Error{...}, not the value.
func (e *Error) Error() string {
	return fmt.Sprintf("validation failed on %d field(s)", len(e.Fields))
}
