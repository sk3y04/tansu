package webapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/sk3y04/tansu/engine"
	"github.com/sk3y04/tansu/internal/app"
)

// Error codes are stable machine codes shared by every error response and by
// the Job/Event DTOs. The engine kinds map 1:1 (the v0.12 typed errors cover
// every failure path, so no string matching is needed); the web codes cover
// transport-level failures the engine never sees.
const (
	CodeValidation        = "validation"
	CodeAuthRequired      = "authentication_required"
	CodeUnsupportedSource = "unsupported_source"
	CodeRateLimited       = "rate_limited"
	CodeTemporary         = "temporary"
	CodeCanceled          = "canceled"
	CodeExternalTool      = "external_tool"
	CodePermanent         = "permanent"
	CodeUnauthorized      = "unauthorized"
	CodeForbidden         = "forbidden"
	CodeNotFound          = "not_found"
	CodeConflict          = "conflict"
	CodePayloadTooLarge   = "payload_too_large"
	CodeInternal          = "internal"
	CodeInvalidJSON       = "invalid_json"
	CodeMethodNotAllowed  = "method_not_allowed"
)

// errorEnvelope is the single error shape every non-2xx JSON response uses.
// The message is redacted: no token, no cookie values, no raw filesystem
// paths, no panic stacks.
type errorEnvelope struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// APIError is a handler-level failure with a stable code. Handlers wrap
// engine errors through newAPIError so the envelope never string-matches.
type APIError struct {
	Code    string
	Message string
	Status  int
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// newAPIError maps any error onto the envelope: engine typed errors keep
// their kind as the code, everything else becomes CodeInternal with a generic
// message (the concrete error goes to the server log, not the response).
func newAPIError(err error) *APIError {
	if err == nil {
		return nil
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr
	}
	var appErr *app.Error
	if errors.As(err, &appErr) {
		status := appErr.Status
		if status == 0 {
			status = statusForCode(appErr.Code)
		}
		return &APIError{Code: appErr.Code, Message: appErr.Message, Status: status}
	}
	if kind := engine.ErrorKindOf(err); kind != "" {
		return &APIError{Code: string(kind), Message: err.Error(), Status: statusForKind(kind)}
	}
	return &APIError{Code: CodeInternal, Message: "internal error", Status: http.StatusInternalServerError}
}

func statusForKind(kind engine.ErrorKind) int {
	switch kind {
	case engine.ErrorValidation:
		return http.StatusBadRequest
	case engine.ErrorAuthRequired:
		return http.StatusForbidden
	case engine.ErrorUnsupportedSource:
		return http.StatusUnprocessableEntity
	case engine.ErrorRateLimited:
		return http.StatusTooManyRequests
	case engine.ErrorCanceled:
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

func statusForCode(code string) int {
	switch code {
	case CodeValidation:
		return http.StatusBadRequest
	case CodeNotFound:
		return http.StatusNotFound
	case CodeConflict:
		return http.StatusConflict
	case CodeTemporary:
		return http.StatusServiceUnavailable
	case CodePayloadTooLarge:
		return http.StatusRequestEntityTooLarge
	case CodeUnauthorized:
		return http.StatusUnauthorized
	case CodeForbidden:
		return http.StatusForbidden
	default:
		return http.StatusInternalServerError
	}
}

func internalErr(msg string) *APIError {
	return &APIError{Code: CodeInternal, Message: msg, Status: http.StatusInternalServerError}
}

func writeError(w http.ResponseWriter, err error) {
	apiErr := newAPIError(err)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(apiErr.Status)
	_ = json.NewEncoder(w).Encode(errorEnvelope{Error: errorBody{Code: apiErr.Code, Message: apiErr.Message}})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// decodeJSON reads one JSON object with DisallowUnknownFields: the contract
// rejects unknown fields, so a typo'd client payload fails loudly instead of
// being silently ignored.
func decodeJSON[T any](r *http.Request, maxBytes int64) (*T, error) {
	if maxBytes <= 0 {
		maxBytes = defaultBodyLimit
	}
	r.Body = http.MaxBytesReader(nil, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var out T
	if err := dec.Decode(&out); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, &APIError{Code: CodePayloadTooLarge, Message: fmt.Sprintf("request body exceeds %d bytes", maxBytes), Status: http.StatusRequestEntityTooLarge}
		}
		return nil, &APIError{Code: CodeInvalidJSON, Message: "malformed request body", Status: http.StatusBadRequest}
	}
	// Reject trailing garbage (a second JSON value) but allow whitespace.
	if extra, err := dec.Token(); err != nil {
		if !errors.Is(err, io.EOF) {
			return nil, &APIError{Code: CodeInvalidJSON, Message: "unexpected trailing data in request body", Status: http.StatusBadRequest}
		}
	} else if _, ok := extra.(json.Delim); ok {
		return nil, &APIError{Code: CodeInvalidJSON, Message: "unexpected trailing data in request body", Status: http.StatusBadRequest}
	}
	return &out, nil
}
