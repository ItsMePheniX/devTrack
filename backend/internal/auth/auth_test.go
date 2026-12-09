package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func testPrincipal(kind Kind) Principal {
	return Principal{ID: pgtype.UUID{Bytes: [16]byte{1, 2, 3}, Valid: true}, Kind: kind}
}

// TestPermissionMatrix pins the full RBAC table, so any policy change that
// widens or narrows access shows up as a failing test.
func TestPermissionMatrix(t *testing.T) {
	authz, err := NewAuthorizer()
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string][]Action{
		"human/owner": {ActWorkspaceRead, ActWorkspaceManage, ActProjectCreate, ActProjectRead, ActProjectUpdate, ActProjectDelete,
			ActTaskCreate, ActTaskRead, ActTaskUpdate, ActTaskDelete, ActCommentCreate, ActDependencyWrite, ActJobCreate, ActJobRead, ActJobReview, ActJobCancel},
		"human/admin": {ActWorkspaceRead, ActWorkspaceManage, ActProjectCreate, ActProjectRead, ActProjectUpdate, ActProjectDelete,
			ActTaskCreate, ActTaskRead, ActTaskUpdate, ActTaskDelete, ActCommentCreate, ActDependencyWrite, ActJobCreate, ActJobRead, ActJobReview, ActJobCancel},
		"human/member": {ActWorkspaceRead, ActProjectCreate, ActProjectRead, ActProjectUpdate,
			ActTaskCreate, ActTaskRead, ActTaskUpdate, ActTaskDelete, ActCommentCreate, ActDependencyWrite, ActJobCreate, ActJobRead, ActJobReview, ActJobCancel},
		"agent/agent": {ActWorkspaceRead, ActProjectRead, ActTaskRead, ActCommentCreate, ActJobRead, ActJobClaim, ActJobReport},
		// Role/kind mismatches must get nothing.
		"agent/owner":  {},
		"human/agent":  {},
		"human/":       {},
		"human/viewer": {},
	}
	for subject, want := range allowed {
		kind, role, _ := strings.Cut(subject, "/")
		p := testPrincipal(Kind(kind))
		wantSet := map[Action]bool{}
		for _, a := range want {
			wantSet[a] = true
		}
		for _, a := range AllActions {
			got := authz.Allowed(p, role, a, "ws-1")
			if got != wantSet[a] {
				t.Errorf("%s %s: got allowed=%v, want %v", subject, a, got, wantSet[a])
			}
		}
	}
}

func TestTokenRoundTrip(t *testing.T) {
	iss := NewTokenIssuer(strings.Repeat("s", 32), time.Hour)
	tok, _, err := iss.Issue("user-123", "session-9")
	if err != nil {
		t.Fatal(err)
	}
	id, sid, err := iss.Verify(tok)
	if err != nil || id != "user-123" || sid != "session-9" {
		t.Fatalf("Verify = %q, %q, %v", id, sid, err)
	}
}

func TestTokenRejected(t *testing.T) {
	secret := strings.Repeat("s", 32)
	iss := NewTokenIssuer(secret, time.Hour)
	good, _, _ := iss.Issue("u", "s")

	expired := NewTokenIssuer(secret, time.Hour)
	expired.now = func() time.Time { return time.Now().Add(-2 * time.Hour) }
	old, _, _ := expired.Issue("u", "s")

	other, _, _ := NewTokenIssuer(strings.Repeat("x", 32), time.Hour).Issue("u", "s")

	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.RegisteredClaims{
		Issuer: issuer, Subject: "u", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)

	// A token from before sessions existed (no "sid" claim).
	noSession, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Issuer: issuer, Subject: "u", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).SignedString([]byte(secret))

	for name, tok := range map[string]string{
		"no session":   noSession,
		"expired":      old,
		"wrong secret": other,
		"alg none":     none,
		"tampered":     good[:len(good)-2] + "xx",
		"garbage":      "not-a-token",
	} {
		if _, _, err := iss.Verify(tok); err == nil {
			t.Errorf("%s: token was accepted", name)
		}
	}
}

func TestPassword(t *testing.T) {
	hash, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword("correct horse", hash) || CheckPassword("wrong", hash) {
		t.Fatal("password check gave the wrong answer")
	}
	if ValidatePassword("short") == nil || ValidatePassword(strings.Repeat("a", 73)) == nil {
		t.Fatal("length rules not enforced")
	}
}

func TestAgentKey(t *testing.T) {
	key, hash, err := NewAgentKey()
	if err != nil {
		t.Fatal(err)
	}
	if !IsAgentKey(key) || string(HashAgentKey(key)) != string(hash) {
		t.Fatal("agent key prefix or hash mismatch")
	}
	key2, _, _ := NewAgentKey()
	if key == key2 {
		t.Fatal("keys are not random")
	}
}
