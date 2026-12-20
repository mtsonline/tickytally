// Package apperr holds typed errors that the API turns into
// {"error": {"code", "message"}} with a fitting HTTP status.
package apperr

import (
	"errors"
	"net/http"
)

// Error is an error meant for the caller. Message is a translation key
// (see web/i18n) so the frontend shows it in the person's language.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func mk(status int, code string) func(msg string) *Error {
	return func(msg string) *Error { return &Error{status, code, msg} }
}

var (
	BadRequest   = mk(http.StatusBadRequest, "bad_request")
	Unauthorized = mk(http.StatusUnauthorized, "unauthorized")
	Forbidden    = mk(http.StatusForbidden, "forbidden")
	NotFound     = mk(http.StatusNotFound, "not_found")
	Conflict     = mk(http.StatusConflict, "conflict")
	RateLimited  = mk(http.StatusTooManyRequests, "rate_limited")
	Unavailable  = mk(http.StatusBadGateway, "unavailable") // a service this one needs does not answer
)

// As returns the *Error in err, or an internal error.
func As(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{http.StatusInternalServerError, "internal", "err.internal"}
}
