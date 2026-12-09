// Package httpx holds the small pieces every handler needs on top of
// net/http: JSON encoding/decoding with limits, a typed API error, and an
// adapter that lets handlers return errors instead of writing them.
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
)

// maxBodyBytes bounds request bodies so a client can't exhaust memory.
const maxBodyBytes = 1 << 20 // 1 MiB

// Error is an error that maps to a specific HTTP response. Anything that is
// not an *Error becomes a generic 500 so internals never leak to clients.
type Error struct {
	Status  int               `json:"-"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (e *Error) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message) }

// Constructors for the errors handlers use most.
func BadRequest(msg string) *Error { return &Error{Status: 400, Code: "bad_request", Message: msg} }
func Unauthorized(msg string) *Error {
	return &Error{Status: 401, Code: "unauthorized", Message: msg}
}
func Forbidden() *Error {
	return &Error{Status: 403, Code: "forbidden", Message: "you are not allowed to do this"}
}
func NotFound(what string) *Error {
	return &Error{Status: 404, Code: "not_found", Message: what + " not found"}
}
func Conflict(code, msg string) *Error { return &Error{Status: 409, Code: code, Message: msg} }
func TooManyRequests(msg string) *Error {
	return &Error{Status: 429, Code: "too_many_requests", Message: msg}
}

// Validation collects per-field problems into one 422 response.
type Validation map[string]string

// Check records msg for field when ok is false.
func (v Validation) Check(ok bool, field, msg string) {
	if !ok {
		if _, exists := v[field]; !exists {
			v[field] = msg
		}
	}
}

// Err returns nil if there were no problems, otherwise a 422 *Error.
func (v Validation) Err() error {
	if len(v) == 0 {
		return nil
	}
	return &Error{Status: 422, Code: "validation_failed", Message: "request has invalid fields", Fields: v}
}

// HandlerFunc is an http.HandlerFunc that may return an error.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Handle adapts a HandlerFunc to http.Handler and turns returned errors into
// JSON responses. Unknown errors are logged with the request ID and reported
// to the client as a plain 500.
func Handle(log *slog.Logger, fn HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := fn(w, r)
		if err == nil {
			return
		}
		var apiErr *Error
		if !errors.As(err, &apiErr) {
			log.ErrorContext(r.Context(), "unhandled error", "err", err, "method", r.Method, "path", r.URL.Path)
			apiErr = &Error{Status: 500, Code: "internal_error", Message: "internal server error"}
		}
		WriteError(w, apiErr)
	})
}

// WriteJSON writes v as JSON with the given status code.
func WriteJSON(w http.ResponseWriter, status int, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode response: %w", err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, err = w.Write(append(body, '\n'))
	return err
}

// WriteError writes an *Error in the standard {"error": {...}} envelope.
func WriteError(w http.ResponseWriter, e *Error) {
	_ = WriteJSON(w, e.Status, map[string]*Error{"error": e})
}

// ReadJSON decodes exactly one JSON object from the request body into dst.
// Unknown fields, trailing data and oversized bodies are rejected with a
// clear 400 instead of being silently ignored.
func ReadJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		return &Error{Status: 415, Code: "unsupported_media_type", Message: "Content-Type must be application/json"}
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var syntaxErr *json.SyntaxError
		var typeErr *json.UnmarshalTypeError
		var maxErr *http.MaxBytesError
		switch {
		case errors.As(err, &syntaxErr):
			return BadRequest(fmt.Sprintf("malformed JSON at byte %d", syntaxErr.Offset))
		case errors.Is(err, io.ErrUnexpectedEOF):
			return BadRequest("malformed JSON")
		case errors.As(err, &typeErr):
			if typeErr.Field != "" {
				return BadRequest(fmt.Sprintf("field %q has the wrong type", typeErr.Field))
			}
			return BadRequest("body has the wrong type")
		case errors.Is(err, io.EOF):
			return BadRequest("request body must not be empty")
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			return BadRequest("unknown field " + strings.TrimPrefix(err.Error(), "json: unknown field "))
		case errors.As(err, &maxErr):
			return &Error{Status: 413, Code: "body_too_large", Message: fmt.Sprintf("body must be at most %d bytes", maxErr.Limit)}
		default:
			return BadRequest("invalid request body")
		}
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return BadRequest("body must contain a single JSON object")
	}
	return nil
}
