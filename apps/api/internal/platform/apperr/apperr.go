// Package apperr defines the error type shared by every module.
package apperr

import "net/http"

// Error is a business error that is safe to show to API clients.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"error"`
}

func (e *Error) Error() string { return e.Message }

// Is matches errors by code so errors.Is works across copies.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// New builds an Error.
func New(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// Invalid is a 400 validation error.
func Invalid(message string) *Error { return New(http.StatusBadRequest, "invalid_input", message) }

// Errors common to several modules.
var (
	ErrUnauthorized = New(http.StatusUnauthorized, "unauthorized", "authentification requise")
	ErrForbidden    = New(http.StatusForbidden, "forbidden", "action non autorisée")
	ErrNotFound     = New(http.StatusNotFound, "not_found", "ressource introuvable")
)
