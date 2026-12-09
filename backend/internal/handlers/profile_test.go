package handlers_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestProfileReadAndEdit(t *testing.T) {
	e := newEnv(t)
	ada, ws := e.register("ada@example.com")
	adaID := e.meID(ada)

	p := e.must(201, e.do("POST", "/api/v1/workspaces/"+ws+"/projects", ada, map[string]any{"key": "api", "name": "API"}))
	pid := str(p.body, "id")
	for range 2 {
		e.must(201, e.do("POST", "/api/v1/projects/"+pid+"/tasks", ada, map[string]any{"title": "mine", "assignee_id": adaID}))
	}
	e.must(201, e.do("POST", "/api/v1/projects/"+pid+"/tasks", ada, map[string]any{"title": "nobody's"}))

	r := e.must(200, e.do("GET", "/api/v1/me/profile", ada, nil))
	if r.body["has_password"] != true || len(r.body["identities"].([]any)) != 0 || r.body["active_sessions"] != float64(1) {
		t.Fatalf("profile: %s", r.raw)
	}
	w := r.body["workspaces"].([]any)[0].(map[string]any)
	if w["role"] != "owner" || w["assigned"].(map[string]any)["TODO"] != float64(2) {
		t.Fatalf("profile workspace: %v", w)
	}

	r = e.must(200, e.do("PATCH", "/api/v1/me", ada, map[string]any{"full_name": "  Ada L  ", "avatar_url": "https://img.example/a.png"}))
	if str(r.body, "full_name") != "Ada L" || str(r.body, "avatar_url") != "https://img.example/a.png" {
		t.Fatalf("update: %s", r.raw)
	}
	// Omitted fields are kept; "" removes the avatar.
	r = e.must(200, e.do("PATCH", "/api/v1/me", ada, map[string]any{"avatar_url": ""}))
	if str(r.body, "full_name") != "Ada L" || r.body["avatar_url"] != nil {
		t.Fatalf("clear avatar: %s", r.raw)
	}
	r = e.must(422, e.do("PATCH", "/api/v1/me", ada, map[string]any{"full_name": " ", "avatar_url": "http://img.example/a.png"}))
	fields := r.body["error"].(map[string]any)["fields"].(map[string]any)
	if fields["full_name"] == nil || fields["avatar_url"] == nil {
		t.Fatalf("validation: %s", r.raw)
	}
	e.must(401, e.do("GET", "/api/v1/me/profile", "", nil))
}

func TestChangePassword(t *testing.T) {
	e := newEnv(t)
	e.register("ada@example.com")
	here, _ := e.login("ada@example.com")
	there, _ := e.login("ada@example.com") // another device

	r := e.must(422, e.do("PUT", "/api/v1/me/password", here, map[string]any{"current_password": "wrong-one", "new_password": "x"}))
	fields := r.body["error"].(map[string]any)["fields"].(map[string]any)
	if fields["current_password"] == nil || fields["new_password"] == nil {
		t.Fatalf("validation: %s", r.raw)
	}

	e.must(204, e.do("PUT", "/api/v1/me/password", here, map[string]any{"current_password": "password123", "new_password": "brand-new-pass"}))
	e.must(200, e.do("GET", "/api/v1/me", here, nil))  // this session keeps working
	e.must(401, e.do("GET", "/api/v1/me", there, nil)) // every other one ended
	e.must(401, e.do("POST", "/api/v1/auth/login", "", map[string]any{"email": "ada@example.com", "password": "password123"}))
	e.must(200, e.do("POST", "/api/v1/auth/login", "", map[string]any{"email": "ada@example.com", "password": "brand-new-pass"}))
}

func TestOAuthOnlyUserSetsFirstPassword(t *testing.T) {
	e := newEnv(t)
	f := newFakeProvider(t)
	f.install(e)
	f.setGoogle("g-1", "gina@example.com", true)
	token := newBrowser(e).signIn(f, "google")

	r := e.must(200, e.do("GET", "/api/v1/me/profile", token, nil))
	ids := r.body["identities"].([]any)
	if r.body["has_password"] != false || len(ids) != 1 || ids[0].(map[string]any)["provider"] != "google" {
		t.Fatalf("oauth-only profile: %s", r.raw)
	}
	// No current password exists, so none is asked for.
	e.must(204, e.do("PUT", "/api/v1/me/password", token, map[string]any{"new_password": "first-password"}))
	e.must(200, e.do("POST", "/api/v1/auth/login", "", map[string]any{"email": "gina@example.com", "password": "first-password"}))
}

// startLink asks the API to link provider for the token's user, keeps the
// flow cookie in the browser and returns the state for the callback.
func (b *browser) startLink(f *fakeProvider, token, provider string) (state string, status int) {
	b.t.Helper()
	req, _ := http.NewRequest("POST", b.e.srv.URL+"/api/v1/me/identities/"+provider, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", res.StatusCode
	}
	var body struct{ URL string }
	_ = json.NewDecoder(res.Body).Decode(&body)
	u, _ := url.Parse(body.URL)
	f.mu.Lock()
	f.challenge = u.Query().Get("code_challenge")
	f.mu.Unlock()
	return u.Query().Get("state"), 200
}

func TestLinkIdentityFromProfile(t *testing.T) {
	e := newEnv(t)
	f := newFakeProvider(t)
	f.install(e)
	ada, _ := e.register("ada@example.com")
	adaID := e.meID(ada)

	// The GitHub email doesn't have to match, and needn't be verified:
	// Ada is signed in, which is the proof that matters here.
	f.setGitHub(42, "ada.personal@example.org", false)
	b := newBrowser(e)
	state, _ := b.startLink(f, ada, "github")
	if loc := b.callback("github", "code=abc&state="+state); loc != "/profile?linked=github" {
		t.Fatalf("link: %s", loc)
	}
	r := e.must(200, e.do("GET", "/api/v1/me/profile", ada, nil))
	if ids := r.body["identities"].([]any); len(ids) != 1 || ids[0].(map[string]any)["provider"] != "github" {
		t.Fatalf("identities after link: %s", r.raw)
	}
	// From now on "Continue with GitHub" signs in to Ada's account.
	if e.meID(newBrowser(e).signIn(f, "github")) != adaID {
		t.Fatal("linked github account did not sign in to ada")
	}

	// Bob can't link the GitHub account Ada owns.
	bob, _ := e.register("bob@example.com")
	b = newBrowser(e)
	state, _ = b.startLink(f, bob, "github")
	if loc := b.callback("github", "code=abc&state="+state); loc != "/profile?oauth_error=identity_taken" {
		t.Fatalf("taken identity: %s", loc)
	}

	// Unknown provider, and no token at all.
	if _, status := newBrowser(e).startLink(f, ada, "gitlab"); status != 404 {
		t.Fatalf("unknown provider: %d", status)
	}
	if _, status := newBrowser(e).startLink(f, "", "github"); status != 401 {
		t.Fatalf("no token: %d", status)
	}
}

// A browser must not be able to edit its own flow cookie, for example to
// link its GitHub account to somebody else's user id.
func TestLinkCookieCannotBeForged(t *testing.T) {
	e := newEnv(t)
	f := newFakeProvider(t)
	f.install(e)
	ada, _ := e.register("ada@example.com")
	mallory, _ := e.register("mallory@example.com")
	f.setGitHub(666, "mallory@example.com", true)

	b := newBrowser(e)
	state, _ := b.startLink(f, mallory, "github")
	u, _ := url.Parse(e.srv.URL + "/api/v1/auth/oauth/")
	var flow *http.Cookie
	for _, c := range b.c.Jar.Cookies(u) {
		if c.Name == "devtrack_oauth" {
			flow = c
		}
	}
	if flow == nil {
		t.Fatal("no flow cookie")
	}
	payload, sig, _ := strings.Cut(flow.Value, ".")
	raw, _ := base64.RawURLEncoding.DecodeString(payload)
	forged := strings.Replace(string(raw), e.meID(mallory), e.meID(ada), 1)
	if forged == string(raw) {
		t.Fatalf("cookie payload doesn't carry the user id: %s", raw)
	}
	b.c.Jar.SetCookies(u, []*http.Cookie{{
		Name: "devtrack_oauth", Value: base64.RawURLEncoding.EncodeToString([]byte(forged)) + "." + sig, Path: "/api/v1/auth/oauth",
	}})
	if loc := b.callback("github", "code=abc&state="+state); loc != "/login?oauth_error=state" {
		t.Fatalf("forged cookie: %s", loc)
	}
	r := e.must(200, e.do("GET", "/api/v1/me/profile", ada, nil))
	if len(r.body["identities"].([]any)) != 0 {
		t.Fatalf("forged link went through: %s", r.raw)
	}
}
