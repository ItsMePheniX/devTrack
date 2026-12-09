package auth

import (
	"crypto/rand"
	"encoding/base64"
	"strings"
)

// RefreshTokenPrefix marks refresh tokens, like AgentKeyPrefix for API keys.
const RefreshTokenPrefix = "dtr_"

// NewRefreshToken returns a fresh random refresh token and the hash to store
// in auth_sessions.refresh_hash. Like agent keys, it has 256 bits of
// entropy, so SHA-256 is enough.
func NewRefreshToken() (token string, hash []byte, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	token = RefreshTokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	return token, HashAgentKey(token), nil
}

// HashRefreshToken returns the stored hash of a refresh token, or nil if the
// value doesn't look like one (so garbage never reaches the database).
func HashRefreshToken(token string) []byte {
	if !strings.HasPrefix(token, RefreshTokenPrefix) || len(token) > 100 {
		return nil
	}
	return HashAgentKey(token)
}
