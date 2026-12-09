// Package handlers implements the devTrack HTTP API.
//
// Request flow for a protected endpoint:
//
//	middleware.Authenticate -> handler -> load resource -> authorize (Cedar)
//	-> business rules -> database (sqlc, in a transaction when needed)
//
// Resources a caller can't see return 404, not 403, so the API doesn't leak
// which IDs exist in other workspaces. 403 is only returned to members who
// lack a specific permission.
package handlers

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"devtrack/internal/auth"
	"devtrack/internal/db"
	"devtrack/internal/httpx"
	"devtrack/internal/middleware"
	"devtrack/internal/oauth"
)

// QueueSettings are the agent job queue limits (see config.Config).
type QueueSettings struct {
	LeaseDuration time.Duration
	QueueLimit    int
	MaxRunning    int
	MaxAttempts   int
}

// SessionSettings configure human login sessions (see config.Config).
type SessionSettings struct {
	RefreshTTL   time.Duration // session lifetime
	CookieSecure bool          // Secure flag on the refresh cookie
}

// API holds the dependencies shared by all handlers.
type API struct {
	pool   *pgxpool.Pool
	q      *db.Queries
	authz  *auth.Authorizer
	tokens *auth.TokenIssuer
	log    *slog.Logger
	queue  QueueSettings
	sess   SessionSettings
	oauth  map[string]*oauth.Provider // sign-in providers by name; see SetOAuthProviders

	// Rate limits on the auth endpoints; nil means off. See SetAuthRateLimits.
	authPerIP     *middleware.Limiter // requests per client IP
	loginFailures *middleware.Limiter // failed logins per email

	// oauthKey signs the OAuth flow cookie, so a browser can't edit it
	// (for example to link its provider account to someone else's user).
	// Random per process: a restart only cancels sign-ins in progress.
	oauthKey []byte

	// dummyHash is compared against on logins for unknown emails so both
	// paths take the same time (no user enumeration via timing).
	dummyHash string
}

func New(pool *pgxpool.Pool, authz *auth.Authorizer, tokens *auth.TokenIssuer, log *slog.Logger, queue QueueSettings, sess SessionSettings) (*API, error) {
	dummy, err := auth.HashPassword("dummy-password-for-timing")
	if err != nil {
		return nil, err
	}
	oauthKey := make([]byte, 32)
	if _, err := rand.Read(oauthKey); err != nil {
		return nil, err
	}
	return &API{
		oauthKey:  oauthKey,
		pool:      pool,
		q:         db.New(pool),
		authz:     authz,
		tokens:    tokens,
		log:       log,
		queue:     queue,
		sess:      sess,
		dummyHash: dummy,
	}, nil
}

// SetAuthRateLimits turns on rate limiting for the sign-in endpoints:
// perIP limits requests to register, login, refresh and OAuth per client
// IP; loginFailures limits failed logins per email, whichever IP they come
// from. Either may be nil to leave that limit off. Call it before Routes.
func (a *API) SetAuthRateLimits(perIP, loginFailures *middleware.Limiter) {
	a.authPerIP = perIP
	a.loginFailures = loginFailures
}

// Queries exposes the query set (used by middleware wiring and the reaper).
func (a *API) Queries() *db.Queries { return a.q }

// h adapts an error-returning handler to http.Handler.
func (a *API) h(fn httpx.HandlerFunc) http.Handler { return httpx.Handle(a.log, fn) }

// withTx runs fn in a transaction: commit if it returns nil, else roll back.
func (a *API) withTx(ctx context.Context, fn func(q *db.Queries) error) error {
	return pgx.BeginFunc(ctx, a.pool, func(tx pgx.Tx) error {
		return fn(a.q.WithTx(tx))
	})
}

// principal returns the authenticated caller. Routes that call it are
// always wrapped in Authenticate, so a missing principal is a wiring bug.
func principal(r *http.Request) auth.Principal {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		panic("handlers: route is missing the Authenticate middleware")
	}
	return p
}

// authorize checks that the caller is a member of the workspace and that
// Cedar allows the action. what names the resource for the 404 message.
func (a *API) authorize(ctx context.Context, q *db.Queries, p auth.Principal, workspaceID pgtype.UUID, action auth.Action, what string) (role string, err error) {
	role, err = q.GetMemberRole(ctx, db.GetMemberRoleParams{WorkspaceID: workspaceID, UserID: p.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", httpx.NotFound(what)
	}
	if err != nil {
		return "", err
	}
	if !a.authz.Allowed(p, role, action, workspaceID.String()) {
		return "", httpx.Forbidden()
	}
	return role, nil
}

// pathUUID parses a UUID path parameter. Malformed IDs are reported as not
// found, the same as IDs that don't exist.
func pathUUID(r *http.Request, name, what string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(r.PathValue(name)); err != nil {
		return id, httpx.NotFound(what)
	}
	return id, nil
}

// parseUUID parses a UUID from a request body field.
func parseUUID(s string) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if err := id.Scan(s); err != nil {
		return id, false
	}
	return id, true
}

// Postgres error codes we translate into client errors.
const (
	pgUniqueViolation     = "23505"
	pgForeignKeyViolation = "23503"
	pgCheckViolation      = "23514"
)

// pgCode returns the SQLSTATE code and constraint name of a Postgres error.
func pgCode(err error) (code, constraint string) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code, pgErr.ConstraintName
	}
	return "", ""
}

// notFoundIfNoRows turns pgx.ErrNoRows into a 404 for what.
func notFoundIfNoRows(err error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound(what)
	}
	return err
}
