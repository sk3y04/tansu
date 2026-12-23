package resolve

import (
	"fmt"
)

// ErrorCategory classifies a resolution or transfer failure.
type ErrorCategory string

// Error categories reported in Error.Category.
const (
	ErrAuth           ErrorCategory = "auth"
	ErrRateLimit      ErrorCategory = "rate_limit"
	ErrUnavailable    ErrorCategory = "unavailable"
	ErrUnsupported    ErrorCategory = "unsupported_url"
	ErrResolveFailure ErrorCategory = "resolve_failure"
	ErrTransfer       ErrorCategory = "transfer_failure"
)

// Error is a categorized resolve failure that supports errors.Is matching by
// category.
type Error struct {
	Category ErrorCategory `json:"category"`
	Message  string        `json:"message"`
	Cause    error         `json:"-"`
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("[%s] %s: %v", e.Category, e.Message, e.Cause)
	}
	return fmt.Sprintf("[%s] %s", e.Category, e.Message)
}

func (e *Error) Unwrap() error { return e.Cause }

// Is matches by category. An Error with an empty category is a wildcard, so
// errors.Is(err, &Error{}) reports "this is a resolve error" without naming one.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	if !ok {
		return false
	}
	return t.Category == "" || e.Category == t.Category
}

// NewError constructs an Error with the given category, message, and cause.
func NewError(category ErrorCategory, message string, cause error) *Error {
	return &Error{Category: category, Message: message, Cause: cause}
}
