package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const issuer = "devtrack"

// TokenIssuer signs and verifies the short-lived HS256 access tokens given
// to humans. Each token names the login session it belongs to (claim "sid"),
// so revoking the session (logout) invalidates it before it expires.
// Agents never get JWTs; they use API keys (see apikey.go).
type TokenIssuer struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time // replaceable in tests
}

func NewTokenIssuer(secret string, ttl time.Duration) *TokenIssuer {
	return &TokenIssuer{secret: []byte(secret), ttl: ttl, now: time.Now}
}

type claims struct {
	SessionID string `json:"sid"`
	jwt.RegisteredClaims
}

// Issue returns a signed token whose subject is the user's ID.
func (t *TokenIssuer) Issue(userID, sessionID string) (token string, expiresAt time.Time, err error) {
	now := t.now()
	expiresAt = now.Add(t.ttl)
	claims := claims{
		SessionID: sessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}
	token, err = jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(t.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign token: %w", err)
	}
	return token, expiresAt, nil
}

// ErrInvalidToken covers every reason a token is rejected. Callers should
// not tell clients which check failed.
var ErrInvalidToken = errors.New("invalid or expired token")

// Verify checks signature, algorithm, issuer and expiry and returns the
// user ID (subject) and session ID. Tokens without a session are rejected.
func (t *TokenIssuer) Verify(token string) (userID, sessionID string, err error) {
	var claims claims
	_, err = jwt.ParseWithClaims(token, &claims,
		func(*jwt.Token) (any, error) { return t.secret, nil },
		// Pin the algorithm: refuses "none" and algorithm-confusion attacks.
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(t.now),
	)
	if err != nil || claims.Subject == "" || claims.SessionID == "" {
		return "", "", ErrInvalidToken
	}
	return claims.Subject, claims.SessionID, nil
}
