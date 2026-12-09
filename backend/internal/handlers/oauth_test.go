package handlers_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"devtrack/internal/oauth"
)

// fakeProvider stands in for Google and GitHub: it hands out tokens for
// any code (after checking the PKCE verifier) and serves whatever profile
// the test put in it.
type fakeProvider struct {
	t   *testing.T
	srv *httptest.Server

	mu        sync.Mutex
	challenge string // code_challenge from the last consent URL
	google    map[string]any
	ghUser    map[string]any
	ghEmails  []map[string]any
}

func newFakeProvider(t *testing.T) *fakeProvider {
	f := &fakeProvider{t: t}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"fake-token","token_type":"bearer"}`))
	})
	serve := func(get func() any) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer fake-token" {
				http.Error(w, "no token", http.StatusUnauthorized)
				return
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			_ = json.NewEncoder(w).Encode(get())
		}
	}
	mux.HandleFunc("GET /v1/userinfo", serve(func() any { return f.google }))
	mux.HandleFunc("GET /user", serve(func() any { return f.ghUser }))
	mux.HandleFunc("GET /user/emails", serve(func() any { return f.ghEmails }))
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeProvider) setGoogle(sub, email string, verified bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.google = map[string]any{"sub": sub, "email": email, "email_verified": verified, "name": "G " + sub}
}

func (f *fakeProvider) setGitHub(id int, email string, verified bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ghUser = map[string]any{"id": id, "login": "octo", "name": ""}
	f.ghEmails = []map[string]any{
		{"email": "other@example.com", "primary": false, "verified": true},
		{"email": email, "primary": true, "verified": verified},
	}
}

func (f *fakeProvider) install(e *testEnv) {
	u := f.srv.URL
	e.api.SetOAuthProviders(
		oauth.Google("gid", "gsecret", e.srv.URL+"/api/v1/auth/oauth/google/callback").WithURLs(u+"/auth", u+"/token", u),
		oauth.GitHub("hid", "hsecret", e.srv.URL+"/api/v1/auth/oauth/github/callback").WithURLs(u+"/auth", u+"/token", u),
	)
}

// browser is a cookie-keeping client that doesn't follow redirects, so the
// test can look at each hop.
type browser struct {
	t *testing.T
	e *testEnv
	c *http.Client
}

func newBrowser(e *testEnv) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{t: e.t, e: e, c: &http.Client{
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (b *browser) send(method, path string) *http.Response {
	b.t.Helper()
	req, _ := http.NewRequest(method, b.e.srv.URL+path, nil)
	res, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	res.Body.Close()
	return res
}

// start opens the start URL and returns the state the provider would get.
func (b *browser) start(f *fakeProvider, provider, next string) string {
	b.t.Helper()
	res := b.send("GET", "/api/v1/auth/oauth/"+provider+"/start?next="+url.QueryEscape(next))
	if res.StatusCode != http.StatusFound {
		b.t.Fatalf("start: status %d", res.StatusCode)
	}
	loc, _ := url.Parse(res.Header.Get("Location"))
	q := loc.Query()
	if !strings.HasPrefix(loc.String(), f.srv.URL+"/auth") || q.Get("code_challenge_method") != "S256" || q.Get("state") == "" {
		b.t.Fatalf("start redirected to %s", loc)
	}
	f.mu.Lock()
	f.challenge = q.Get("code_challenge")
	f.mu.Unlock()
	return q.Get("state")
}

// callback finishes the flow and returns where the browser is sent next.
func (b *browser) callback(provider, query string) string {
	b.t.Helper()
	res := b.send("GET", "/api/v1/auth/oauth/"+provider+"/callback?"+query)
	if res.StatusCode != http.StatusSeeOther {
		b.t.Fatalf("callback: status %d", res.StatusCode)
	}
	return res.Header.Get("Location")
}

// signIn runs the whole flow and returns the access token from /refresh.
func (b *browser) signIn(f *fakeProvider, provider string) string {
	b.t.Helper()
	state := b.start(f, provider, "/w/somewhere")
	if loc := b.callback(provider, "code=abc&state="+state); loc != "/auth/callback?next=%2Fw%2Fsomewhere" {
		b.t.Fatalf("callback redirected to %s", loc)
	}
	req, _ := http.NewRequest("POST", b.e.srv.URL+"/api/v1/auth/refresh", nil)
	res, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	if res.StatusCode != 200 {
		b.t.Fatalf("refresh after oauth: status %d %v", res.StatusCode, body)
	}
	return body["token"].(string)
}

func (e *testEnv) meID(token string) string {
	e.t.Helper()
	return str(e.must(200, e.do("GET", "/api/v1/me", token, nil)).body, "user", "id")
}

func TestOAuthProvidersList(t *testing.T) {
	e := newEnv(t)
	r := e.must(200, e.do("GET", "/api/v1/auth/providers", "", nil))
	if got := r.body["providers"].([]any); len(got) != 0 {
		t.Fatalf("no providers configured, got %v", got)
	}
	e.must(404, e.do("GET", "/api/v1/auth/oauth/google/start", "", nil))

	newFakeProvider(t).install(e)
	r = e.must(200, e.do("GET", "/api/v1/auth/providers", "", nil))
	if string(r.raw) != `{"providers":["github","google"]}`+"\n" {
		t.Fatalf("providers: %s", r.raw)
	}
}

func TestOAuthNewUserAndReturningUser(t *testing.T) {
	e := newEnv(t)
	f := newFakeProvider(t)
	f.install(e)

	f.setGoogle("g-1", "New.Person@Example.com", true)
	token := newBrowser(e).signIn(f, "google")
	me := e.must(200, e.do("GET", "/api/v1/me", token, nil))
	if str(me.body, "user", "email") != "new.person@example.com" || len(me.body["workspaces"].([]any)) != 1 {
		t.Fatalf("new oauth user: %s", me.raw)
	}

	// Same Google account, email changed at Google: still the same user.
	f.setGoogle("g-1", "renamed@example.com", true)
	if e.meID(newBrowser(e).signIn(f, "google")) != str(me.body, "user", "id") {
		t.Fatal("returning user got a different account")
	}

	// No password was ever set, so password login must fail.
	e.must(401, e.do("POST", "/api/v1/auth/login", "", map[string]any{"email": "new.person@example.com", "password": "password123"}))
}

func TestOAuthLinksVerifiedEmailOnly(t *testing.T) {
	e := newEnv(t)
	f := newFakeProvider(t)
	f.install(e)
	ada, _ := e.register("ada@example.com")
	adaID := e.meID(ada)

	// Unverified: refused, nothing linked or created.
	f.setGitHub(42, "ada@example.com", false)
	b := newBrowser(e)
	state := b.start(f, "github", "/")
	if loc := b.callback("github", "code=abc&state="+state); loc != "/login?oauth_error=email_unverified" {
		t.Fatalf("unverified email: %s", loc)
	}

	// Verified: signs in to Ada's existing account; her password still works.
	f.setGitHub(42, "ADA@example.com", true)
	if e.meID(newBrowser(e).signIn(f, "github")) != adaID {
		t.Fatal("verified email did not link to the existing account")
	}
	e.login("ada@example.com")

	// A second GitHub account with Ada's email can't take over: she
	// already has a GitHub login.
	f.setGitHub(43, "ada@example.com", true)
	b = newBrowser(e)
	state = b.start(f, "github", "/")
	if loc := b.callback("github", "code=abc&state="+state); loc != "/login?oauth_error=already_linked" {
		t.Fatalf("second github account: %s", loc)
	}
}

func TestOAuthRejectsBadState(t *testing.T) {
	e := newEnv(t)
	f := newFakeProvider(t)
	f.install(e)
	f.setGoogle("g-1", "x@example.com", true)

	// No flow cookie at all (callback opened directly, or a forged link).
	if loc := newBrowser(e).callback("google", "code=abc&state=whatever"); loc != "/login?oauth_error=state" {
		t.Fatalf("missing cookie: %s", loc)
	}

	// Cookie present but the state doesn't match.
	b := newBrowser(e)
	b.start(f, "google", "/")
	if loc := b.callback("google", "code=abc&state=wrong"); loc != "/login?oauth_error=state" {
		t.Fatalf("wrong state: %s", loc)
	}

	// The cookie is single-use: the failed attempt consumed it.
	b = newBrowser(e)
	state := b.start(f, "google", "/")
	b.callback("google", "code=abc&state="+state)
	if loc := b.callback("google", "code=abc&state="+state); loc != "/login?oauth_error=state" {
		t.Fatalf("replayed callback: %s", loc)
	}

	// Flow started for GitHub can't be finished at the Google callback.
	b = newBrowser(e)
	state = b.start(f, "github", "/")
	if loc := b.callback("google", "code=abc&state="+state); loc != "/login?oauth_error=state" {
		t.Fatalf("provider swap: %s", loc)
	}
}

func TestOAuthDeniedAndUnsafeNext(t *testing.T) {
	e := newEnv(t)
	f := newFakeProvider(t)
	f.install(e)

	b := newBrowser(e)
	state := b.start(f, "google", "/")
	if loc := b.callback("google", "error=access_denied&state="+state); loc != "/login?oauth_error=denied" {
		t.Fatalf("denied: %s", loc)
	}

	f.setGoogle("g-2", "y@example.com", true)
	for _, next := range []string{"//evil.example", "/\\evil.example", "https://evil.example", "/login"} {
		b := newBrowser(e)
		state := b.start(f, "google", next)
		if loc := b.callback("google", "code=abc&state="+state); loc != "/auth/callback?next=%2F" {
			t.Fatalf("next %q: redirected to %s", next, loc)
		}
	}
}
