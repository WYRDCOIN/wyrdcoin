// Package errors defines application errors and their HTTP representations.
package errors

import (
	"encoding/json"
	stderrors "errors"
	"net/http"
)

// Error is an application error with an HTTP status and an optional cause.
type Error struct {
	Message    string
	HTTPStatus int
	Cause      error
}

// Error returns the human-readable error message.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return "application error"
}

// Unwrap exposes the underlying cause for errors.Is and errors.As.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// New creates an application error.
func New(message string, status int) *Error {
	return &Error{Message: message, HTTPStatus: status}
}

// Wrap creates an application error that retains cause for inspection.
func Wrap(message string, status int, cause error) *Error {
	return &Error{Message: message, HTTPStatus: status, Cause: cause}
}

// Response is the JSON representation returned to API clients.
type Response struct {
	Message string `json:"message"`
}

// As returns the application error found in err, including through wrapping.
// Unknown errors are mapped to ErrInternal without exposing their details.
func As(err error) *Error {
	var appErr *Error
	if stderrors.As(err, &appErr) {
		return appErr
	}
	return Wrap(http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError, err)
}

// HTTPStatus returns the status associated with err, defaulting to 500 for
// unknown errors or invalid status values.
func HTTPStatus(err error) int {
	appErr := As(err)
	if appErr.HTTPStatus < 400 || appErr.HTTPStatus > 599 {
		return http.StatusInternalServerError
	}
	return appErr.HTTPStatus
}

// WriteHTTP writes an application error as a JSON response. Unknown errors
// receive a generic response, avoiding accidental disclosure of internal details.
func WriteHTTP(w http.ResponseWriter, err error) {
	appErr := As(err)
	status := appErr.HTTPStatus
	if status < 400 || status > 599 {
		status = http.StatusInternalServerError
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Response{Message: appErr.Message})
}
