package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

// AgentKeyPrefix marks agent API keys so the auth middleware can tell them
// apart from JWTs without trying to parse them, and so leaked keys are easy
// to spot in logs and secret scanners.
const AgentKeyPrefix = "dta_"

// NewAgentKey returns a fresh random key (shown to the user once) and the
// hash to store. Keys have 256 bits of entropy, so a fast hash like SHA-256
// is safe here, unlike passwords which need bcrypt.
func NewAgentKey() (key string, hash []byte, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	key = AgentKeyPrefix + base64.RawURLEncoding.EncodeToString(b)
	return key, HashAgentKey(key), nil
}

// HashAgentKey returns the value stored in users.api_key_hash.
func HashAgentKey(key string) []byte {
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}

// IsAgentKey reports whether a bearer token looks like an agent key.
func IsAgentKey(token string) bool { return strings.HasPrefix(token, AgentKeyPrefix) }
