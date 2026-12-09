package middleware

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"

	"devtrack/internal/auth"
	"devtrack/internal/db"
	"devtrack/internal/httpx"
)

// IdempotencyStore is the subset of db.Queries the middleware needs.
type IdempotencyStore interface {
	ReserveIdempotencyKey(ctx context.Context, arg db.ReserveIdempotencyKeyParams) (int64, error)
	GetIdempotencyKey(ctx context.Context, arg db.GetIdempotencyKeyParams) (db.IdempotencyKey, error)
	CompleteIdempotencyKey(ctx context.Context, arg db.CompleteIdempotencyKeyParams) error
	ReleaseIdempotencyKey(ctx context.Context, arg db.ReleaseIdempotencyKeyParams) error
}

const maxIdempotencyBody = 1 << 20

// Idempotency makes POST endpoints safe to retry. When the client sends an
// Idempotency-Key header:
//
//   - first request: the key is reserved, the handler runs, and the response
//     is stored (unless it was a 5xx, so the client can retry those);
//   - same key + same request again: the stored response is replayed with
//     "Idempotent-Replayed: true" and the handler does not run;
//   - same key while the first is still running: 409;
//   - same key with a different body or path: 422.
//
// Keys are scoped per principal and kept for 24 hours. Must run after
// Authenticate. Requests without the header pass through unchanged.
func Idempotency(log *slog.Logger, store IdempotencyStore) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := r.Header.Get("Idempotency-Key")
			if key == "" {
				next.ServeHTTP(w, r)
				return
			}
			if len(key) > 255 {
				httpx.WriteError(w, httpx.BadRequest("Idempotency-Key must be at most 255 characters"))
				return
			}
			p, ok := auth.PrincipalFrom(r.Context())
			if !ok {
				panic("middleware: Idempotency used without Authenticate")
			}

			body, err := io.ReadAll(io.LimitReader(r.Body, maxIdempotencyBody+1))
			if err != nil {
				httpx.WriteError(w, httpx.BadRequest("could not read request body"))
				return
			}
			if len(body) > maxIdempotencyBody {
				httpx.WriteError(w, &httpx.Error{Status: 413, Code: "body_too_large", Message: "request body too large"})
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))

			h := sha256.New()
			h.Write([]byte(r.Method + " " + r.URL.Path + "\n"))
			h.Write(body)
			hash := h.Sum(nil)

			ctx := r.Context()
			reserved, err := store.ReserveIdempotencyKey(ctx, db.ReserveIdempotencyKeyParams{
				PrincipalID: p.ID, Key: key, RequestHash: hash,
			})
			if err != nil {
				log.ErrorContext(ctx, "reserve idempotency key", "err", err)
				httpx.WriteError(w, &httpx.Error{Status: 500, Code: "internal_error", Message: "internal server error"})
				return
			}

			if reserved == 0 {
				replay(w, r, store, log, p, key, hash)
				return
			}

			// We own the key. Run the handler, capturing the response.
			rec := &captureWriter{ResponseWriter: w}
			// Store or release even if the client disconnects mid-request.
			bg := context.WithoutCancel(ctx)
			finished := false
			defer func() {
				if !finished { // handler panicked: let the client retry
					_ = store.ReleaseIdempotencyKey(bg, db.ReleaseIdempotencyKeyParams{PrincipalID: p.ID, Key: key})
				}
			}()

			next.ServeHTTP(rec, r)
			finished = true

			status := rec.status
			if status == 0 {
				status = http.StatusOK
			}
			if status >= 500 {
				err = store.ReleaseIdempotencyKey(bg, db.ReleaseIdempotencyKeyParams{PrincipalID: p.ID, Key: key})
			} else {
				code := int32(status)
				err = store.CompleteIdempotencyKey(bg, db.CompleteIdempotencyKeyParams{
					PrincipalID: p.ID, Key: key, StatusCode: &code, ResponseBody: rec.buf.Bytes(),
				})
			}
			if err != nil {
				log.ErrorContext(ctx, "finish idempotency key", "err", err)
			}
		})
	}
}

func replay(w http.ResponseWriter, r *http.Request, store IdempotencyStore, log *slog.Logger, p auth.Principal, key string, hash []byte) {
	row, err := store.GetIdempotencyKey(r.Context(), db.GetIdempotencyKeyParams{PrincipalID: p.ID, Key: key})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// Released between our insert attempt and this read; ask to retry.
		httpx.WriteError(w, httpx.Conflict("idempotency_retry", "please retry the request"))
		return
	case err != nil:
		log.ErrorContext(r.Context(), "load idempotency key", "err", err)
		httpx.WriteError(w, &httpx.Error{Status: 500, Code: "internal_error", Message: "internal server error"})
		return
	}
	if !bytes.Equal(row.RequestHash, hash) {
		httpx.WriteError(w, &httpx.Error{Status: 422, Code: "idempotency_key_reused",
			Message: "this Idempotency-Key was already used for a different request"})
		return
	}
	if row.CompletedAt == nil || row.StatusCode == nil {
		httpx.WriteError(w, httpx.Conflict("idempotency_in_progress", "a request with this Idempotency-Key is still being processed"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Idempotent-Replayed", "true")
	w.WriteHeader(int(*row.StatusCode))
	_, _ = w.Write(row.ResponseBody)
}

// captureWriter writes through to the client and keeps a copy of the body.
type captureWriter struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (c *captureWriter) WriteHeader(code int) {
	if c.status == 0 {
		c.status = code
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *captureWriter) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	c.buf.Write(b)
	return c.ResponseWriter.Write(b)
}

func (c *captureWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }
