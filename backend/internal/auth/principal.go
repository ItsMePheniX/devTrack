package auth

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"
)

// Kind distinguishes the two kinds of principal. RBAC treats them
// differently: agents get a much smaller set of permissions.
type Kind string

const (
	KindHuman Kind = "human"
	KindAgent Kind = "agent"
)

// Principal is the authenticated caller of a request.
type Principal struct {
	ID   pgtype.UUID
	Kind Kind
	// SessionID is the login session of a human caller (zero for agents).
	SessionID pgtype.UUID
}

// ctxKey is unexported so no other package can read or overwrite the value.
type ctxKey struct{}

// WithPrincipal stores p in ctx. Only the auth middleware should call it.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// PrincipalFrom returns the principal stored by the auth middleware.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}
