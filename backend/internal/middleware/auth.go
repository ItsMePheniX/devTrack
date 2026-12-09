package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"devtrack/internal/auth"
	"devtrack/internal/httpx"
)

// ErrBadCredentials is returned by a Resolver when the token is unknown,
// expired or malformed. Any other error is treated as a server failure.
var ErrBadCredentials = errors.New("bad credentials")

// Resolver turns a bearer token into a principal (JWT for humans, API key
// for agents). It lives outside this package because it needs the database.
type Resolver func(ctx context.Context, token string) (auth.Principal, error)

// Authenticate rejects requests without valid credentials and stores the
// principal in the context for handlers (auth.PrincipalFrom).
func Authenticate(log *slog.Logger, resolve Resolver) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := BearerToken(r)
			if !ok {
				w.Header().Set("WWW-Authenticate", `Bearer realm="devtrack"`)
				httpx.WriteError(w, httpx.Unauthorized("missing bearer token"))
				return
			}
			p, err := resolve(r.Context(), token)
			if err != nil {
				if errors.Is(err, ErrBadCredentials) {
					w.Header().Set("WWW-Authenticate", `Bearer realm="devtrack", error="invalid_token"`)
					httpx.WriteError(w, httpx.Unauthorized("invalid or expired credentials"))
					return
				}
				log.ErrorContext(r.Context(), "resolve principal", "err", err)
				httpx.WriteError(w, &httpx.Error{Status: 500, Code: "internal_error", Message: "internal server error"})
				return
			}
			next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
		})
	}
}
