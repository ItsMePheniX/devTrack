package handlers_test

import (
	"context"
	"net/http"
	"testing"
)

// refreshCookie returns the devtrack_refresh cookie set by a response.
func refreshCookie(t *testing.T, r resp) *http.Cookie {
	t.Helper()
	for _, c := range (&http.Response{Header: r.header}).Cookies() {
		if c.Name == "devtrack_refresh" {
			return c
		}
	}
	return nil
}

func cookieHeader(c *http.Cookie) string { return "Cookie: devtrack_refresh=" + c.Value }

func (e *testEnv) login(email string) (token string, cookie *http.Cookie) {
	e.t.Helper()
	r := e.must(200, e.do("POST", "/api/v1/auth/login", "", map[string]any{"email": email, "password": "password123"}))
	c := refreshCookie(e.t, r)
	if c == nil {
		e.t.Fatal("login did not set the refresh cookie")
	}
	return str(r.body, "token"), c
}

func TestSessionRefreshAndReuse(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	reg := e.must(201, e.do("POST", "/api/v1/auth/register", "", map[string]any{
		"email": "sam@example.com", "password": "password123", "full_name": "Sam",
	}))
	access1 := str(reg.body, "token")
	r1 := refreshCookie(t, reg)
	if r1 == nil {
		t.Fatal("register did not set the refresh cookie")
	}
	if !r1.HttpOnly || r1.SameSite != http.SameSiteStrictMode || r1.Path != "/api/v1/auth" || r1.MaxAge <= 0 {
		t.Fatalf("refresh cookie attributes: %+v", r1)
	}
	e.must(200, e.do("GET", "/api/v1/me", access1, nil))

	// Refresh: new access token and a new refresh token.
	ref := e.must(200, e.do("POST", "/api/v1/auth/refresh", "", nil, cookieHeader(r1)))
	access2 := str(ref.body, "token")
	r2 := refreshCookie(t, ref)
	if access2 == "" || r2 == nil || r2.Value == r1.Value {
		t.Fatalf("refresh should rotate the cookie: %s", ref.raw)
	}
	e.must(200, e.do("GET", "/api/v1/me", access2, nil))

	// Two tabs refreshing at once: the old token right after rotation still
	// gets an access token, but no new cookie.
	race := e.must(200, e.do("POST", "/api/v1/auth/refresh", "", nil, cookieHeader(r1)))
	if refreshCookie(t, race) != nil {
		t.Fatal("a racing refresh must not set a cookie")
	}

	// Later, the old token coming back means it was copied: the whole
	// session ends, for both the thief and the real user.
	if _, err := e.pool.Exec(ctx, `UPDATE auth_sessions SET rotated_at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	e.must(401, e.do("POST", "/api/v1/auth/refresh", "", nil, cookieHeader(r1)))
	e.must(401, e.do("POST", "/api/v1/auth/refresh", "", nil, cookieHeader(r2)))
	e.must(401, e.do("GET", "/api/v1/me", access2, nil))

	// No cookie, garbage cookie, unknown token.
	e.must(401, e.do("POST", "/api/v1/auth/refresh", "", nil))
	e.must(401, e.do("POST", "/api/v1/auth/refresh", "", nil, "Cookie: devtrack_refresh=garbage"))
	e.must(401, e.do("POST", "/api/v1/auth/refresh", "", nil, "Cookie: devtrack_refresh=dtr_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"))

	// Expired session.
	access3, r3 := e.login("sam@example.com")
	if _, err := e.pool.Exec(ctx, `UPDATE auth_sessions SET created_at = now() - interval '2 days', expires_at = now() - interval '1 day' WHERE revoked_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	e.must(401, e.do("GET", "/api/v1/me", access3, nil))
	e.must(401, e.do("POST", "/api/v1/auth/refresh", "", nil, cookieHeader(r3)))
}

func TestLogout(t *testing.T) {
	e := newEnv(t)
	_, slug := e.register("lee@example.com")

	// Logout with the cookie ends that session at once.
	a1, c1 := e.login("lee@example.com")
	a2, _ := e.login("lee@example.com") // another device
	out := e.must(204, e.do("POST", "/api/v1/auth/logout", "", nil, cookieHeader(c1)))
	if c := refreshCookie(t, out); c == nil || c.MaxAge >= 0 {
		t.Fatalf("logout should clear the cookie, got %+v", c)
	}
	e.must(401, e.do("GET", "/api/v1/me", a1, nil))
	e.must(401, e.do("POST", "/api/v1/auth/refresh", "", nil, cookieHeader(c1)))
	e.must(200, e.do("GET", "/api/v1/me", a2, nil)) // other device unaffected

	// Logout with only the bearer token works too.
	e.must(204, e.do("POST", "/api/v1/auth/logout", a2, nil))
	e.must(401, e.do("GET", "/api/v1/me", a2, nil))

	// Logout with nothing is still 204 (safe to call blindly).
	e.must(204, e.do("POST", "/api/v1/auth/logout", "", nil))

	// Logout everywhere.
	a3, _ := e.login("lee@example.com")
	a4, c4 := e.login("lee@example.com")
	e.must(204, e.do("POST", "/api/v1/auth/logout-all", a3, nil))
	e.must(401, e.do("GET", "/api/v1/me", a3, nil))
	e.must(401, e.do("GET", "/api/v1/me", a4, nil))
	e.must(401, e.do("POST", "/api/v1/auth/refresh", "", nil, cookieHeader(c4)))
	e.must(401, e.do("POST", "/api/v1/auth/logout-all", "", nil))

	// Agents have no sessions and can't call logout-all.
	a5, _ := e.login("lee@example.com")
	key := str(e.must(201, e.do("POST", "/api/v1/workspaces/"+slug+"/agents", a5, map[string]any{"name": "bot"})).body, "api_key")
	e.must(403, e.do("POST", "/api/v1/auth/logout-all", key, nil))
	e.must(200, e.do("GET", "/api/v1/me", a5, nil))
}

func TestMaintenanceDeletesDeadSessions(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.register("old@example.com")
	if _, err := e.pool.Exec(ctx, `UPDATE auth_sessions SET revoked_at = now() - interval '2 days'`); err != nil {
		t.Fatal(err)
	}
	e.api.MaintainOnce(ctx)
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM auth_sessions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d dead sessions left", n)
	}
}
