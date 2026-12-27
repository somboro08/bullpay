// Package httpx holds the small HTTP helpers shared by module handlers.
package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/bullpay/api/internal/platform/apperr"
)

// JSON writes v with the given status.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Decode reads a JSON body of at most 1 MiB. An empty body leaves v untouched.
func Decode(w http.ResponseWriter, r *http.Request, v any) error {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v)
	if err != nil && !errors.Is(err, io.EOF) {
		return apperr.Invalid("corps JSON invalide")
	}
	return nil
}

// Handle adapts a handler that returns (status, body, error).
func Handle(fn func(w http.ResponseWriter, r *http.Request) (int, any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		status, body, err := fn(w, r)
		if err != nil {
			var e *apperr.Error
			if !errors.As(err, &e) {
				slog.Error("request failed", "method", r.Method, "route", r.Pattern, "err", err)
				e = apperr.New(http.StatusInternalServerError, "internal", "erreur interne")
			}
			JSON(w, e.Status, e)
			return
		}
		JSON(w, status, body)
	}
}

// List is the envelope of paginated responses.
type List[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

// Page slices items according to the limit and offset query parameters.
func Page[T any](r *http.Request, items []T) List[T] {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	start := min(max(offset, 0), len(items))
	page := items[start:min(start+limit, len(items))]
	if page == nil {
		page = []T{}
	}
	return List[T]{Items: page, Total: len(items)}
}
