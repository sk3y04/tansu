package resolve

import (
	"fmt"
)

type ErrorCategory string

const (
	ErrAuth           ErrorCategory = "auth"
	ErrRateLimit      ErrorCategory = "rate_limit"
	ErrUnavailable    ErrorCategory = "unavailable"
	ErrUnsupported    ErrorCategory = "unsupported_url"
	ErrResolveFailure ErrorCategory = "resolve_failure"
	ErrTransfer       ErrorCategory = "transfer_failure"
)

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
//
// The previous form compared the cause against the target Error, which can never
// be equal, so the wildcard case silently never matched.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	if !ok {
		return false
	}
	return t.Category == "" || e.Category == t.Category
}

func NewError(category ErrorCategory, message string, cause error) *Error {
	return &Error{Category: category, Message: message, Cause: cause}
}
