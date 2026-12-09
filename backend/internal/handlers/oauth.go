package handlers

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"devtrack/internal/db"
	"devtrack/internal/httpx"
	"devtrack/internal/oauth"
)

// Sign in with Google or GitHub.
//
//	GET /auth/oauth/{p}/start?next=/w/x
//	  -> sets the flow cookie (state, PKCE verifier, next; HMAC-signed so
//	     the browser can't alter it), 302 to provider
//	GET /auth/oauth/{p}/callback?code&state
//	  -> checks state, exchanges the code, loads the profile, finds or
//	     creates the user, starts a session (refresh cookie), 303 to
//	     /auth/callback?next=..., where the SPA calls POST /auth/refresh
//	  -> on any failure: 303 to /login?oauth_error=<code>
//
// Which account a profile signs in to:
//  1. the user already linked to this provider account;
//  2. else the user with the same email, if the provider says the email is
//     verified (the provider account is linked to them from now on);
//  3. else a new user with a personal workspace, the same as registering.
//
// Steps 2 and 3 refuse unverified emails: accepting one would let anyone
// claim an address they don't own.
//
// Linking from the profile page (POST /me/identities/{p}, see profile.go)
// uses the same callback: the flow cookie names the signed-in user, the
// identity is added to them, and the browser goes back to /profile.
const (
	oauthCookieName = "devtrack_oauth"
	oauthCookiePath = "/api/v1/auth/oauth"
	// oauthFlowTTL is how long the user has on the provider's consent screen.
	oauthFlowTTL = 10 * time.Minute
	// oauthHTTPTimeout bounds each call to the provider (token, profile).
	oauthHTTPTimeout = 10 * time.Second
)

// Error codes sent to the login page; the SPA turns them into messages.
const (
	oauthErrDenied        = "denied" // user cancelled on the consent screen
	oauthErrState         = "state"  // flow cookie missing, expired or not matching
	oauthErrFailed        = "failed" // provider error or unusable profile
	oauthErrUnverified    = "email_unverified"
	oauthErrAlreadyLinked = "already_linked" // the account already has another login from this provider
	oauthErrIdentityTaken = "identity_taken" // linking: that provider account belongs to another user
)

// errUnverifiedEmail: a new provider login whose email can't be trusted.
var errUnverifiedEmail = errors.New("provider email missing or unverified")

// SetOAuthProviders turns on the given sign-in providers.
func (a *API) SetOAuthProviders(providers ...*oauth.Provider) {
	a.oauth = make(map[string]*oauth.Provider, len(providers))
	for _, p := range providers {
		a.oauth[p.Name] = p
	}
}

// OAuthProviders handles GET /api/v1/auth/providers: the sign-in providers
// that are configured, so the login page shows only working buttons.
func (a *API) OAuthProviders(w http.ResponseWriter, r *http.Request) error {
	names := make([]string, 0, len(a.oauth))
	for name := range a.oauth {
		names = append(names, name)
	}
	slices.Sort(names)
	return httpx.WriteJSON(w, http.StatusOK, map[string]any{"providers": names})
}

// oauthFlow is what the flow cookie carries between start and callback.
type oauthFlow struct {
	Provider string `json:"p"`
	State    string `json:"s"`
	Verifier string `json:"v"`
	Next     string `json:"n"`
	// LinkUser is set when a signed-in user links a provider from their
	// profile; the callback then adds the identity instead of signing in.
	LinkUser string `json:"l,omitempty"`
}

// OAuthStart handles GET /api/v1/auth/oauth/{provider}/start.
func (a *API) OAuthStart(w http.ResponseWriter, r *http.Request) error {
	p, ok := a.oauth[r.PathValue("provider")]
	if !ok {
		return httpx.NotFound("sign-in provider")
	}
	consent, err := a.beginOAuth(w, p, oauthFlow{Next: safeNext(r.URL.Query().Get("next"))})
	if err != nil {
		return err
	}
	http.Redirect(w, r, consent, http.StatusFound)
	return nil
}

// beginOAuth fills in the flow's secrets, sets the signed flow cookie and
// returns the provider's consent URL.
func (a *API) beginOAuth(w http.ResponseWriter, p *oauth.Provider, flow oauthFlow) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	flow.Provider = p.Name
	flow.State = hex.EncodeToString(b)
	flow.Verifier = oauth2.GenerateVerifier()
	raw, err := json.Marshal(flow)
	if err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     oauthCookieName,
		Value:    base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(a.signFlow(raw)),
		Path:     oauthCookiePath,
		MaxAge:   int(oauthFlowTTL.Seconds()),
		HttpOnly: true,
		Secure:   a.sess.CookieSecure,
		// Lax, not Strict: the callback is a top-level navigation coming
		// from the provider's site, and Strict cookies are withheld there.
		SameSite: http.SameSiteLaxMode,
	})
	w.Header().Set("Cache-Control", "no-store")
	opts := append([]oauth2.AuthCodeOption{oauth2.S256ChallengeOption(flow.Verifier)}, p.AuthOpts...)
	return p.Config.AuthCodeURL(flow.State, opts...), nil
}

func (a *API) signFlow(raw []byte) []byte {
	m := hmac.New(sha256.New, a.oauthKey)
	m.Write(raw)
	return m.Sum(nil)
}

// OAuthCallback handles GET /api/v1/auth/oauth/{provider}/callback.
func (a *API) OAuthCallback(w http.ResponseWriter, r *http.Request) error {
	flow, flowOK := a.readOAuthFlow(r)
	// Sign-in failures go back to the login page, link failures to the profile.
	back := "/login"
	if flowOK && flow.LinkUser != "" {
		back = "/profile"
	}
	fail := func(code string, err error) error {
		if err != nil {
			a.log.WarnContext(r.Context(), "oauth failed", "provider", r.PathValue("provider"), "reason", code, "err", err)
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, back+"?oauth_error="+code, http.StatusSeeOther)
		return nil
	}

	p, ok := a.oauth[r.PathValue("provider")]
	if !ok {
		return httpx.NotFound("sign-in provider")
	}
	// The flow cookie is single-use, whatever happens next.
	a.clearOAuthCookie(w)
	q := r.URL.Query()
	if !flowOK || flow.Provider != p.Name ||
		subtle.ConstantTimeCompare([]byte(flow.State), []byte(q.Get("state"))) != 1 {
		return fail(oauthErrState, nil)
	}
	if e := q.Get("error"); e != "" {
		if e == "access_denied" {
			return fail(oauthErrDenied, nil)
		}
		return fail(oauthErrFailed, errors.New("provider error: "+e))
	}

	ctx, cancel := context.WithTimeout(r.Context(), 2*oauthHTTPTimeout)
	defer cancel()
	ctx = context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Timeout: oauthHTTPTimeout})
	tok, err := p.Config.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		return fail(oauthErrFailed, err)
	}
	prof, err := p.Profile(ctx, tok)
	if err != nil {
		return fail(oauthErrFailed, err)
	}
	if prof.Subject == "" {
		return fail(oauthErrFailed, errors.New("profile has no id"))
	}

	if flow.LinkUser != "" {
		code, err := a.linkIdentity(r.Context(), flow.LinkUser, p.Name, prof)
		if code != "" {
			return fail(code, err)
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, "/profile?linked="+p.Name, http.StatusSeeOther)
		return nil
	}

	user, err := a.oauthUser(r.Context(), p.Name, prof)
	if errors.Is(err, errUnverifiedEmail) {
		return fail(oauthErrUnverified, nil)
	}
	if code, constraint := pgCode(err); code == pgUniqueViolation && constraint == "user_identities_user_id_provider_key" {
		return fail(oauthErrAlreadyLinked, nil)
	}
	if err != nil {
		return fail(oauthErrFailed, err)
	}
	if _, err := a.newSession(w, r, user); err != nil {
		return fail(oauthErrFailed, err)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/auth/callback?next="+url.QueryEscape(flow.Next), http.StatusSeeOther)
	return nil
}

// linkIdentity adds a provider account to a signed-in user. It returns an
// oauth error code ("" on success). The provider's email doesn't have to
// match: the user proved who they are by being signed in, and later
// sign-ins match on the provider's stable id, never on the email.
func (a *API) linkIdentity(ctx context.Context, linkUser, provider string, prof oauth.Profile) (string, error) {
	uid, ok := parseUUID(linkUser)
	if !ok {
		return oauthErrState, nil
	}
	owner, err := a.q.GetIdentityOwner(ctx, db.GetIdentityOwnerParams{Provider: provider, Subject: prof.Subject})
	switch {
	case err == nil && owner == uid:
		return "", nil // linked already: nothing to do
	case err == nil:
		return oauthErrIdentityTaken, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return oauthErrFailed, err
	}
	email, _ := normalizeEmail(prof.Email)
	err = a.q.CreateIdentity(ctx, db.CreateIdentityParams{Provider: provider, Subject: prof.Subject, UserID: uid, Email: email})
	code, constraint := pgCode(err)
	switch {
	case code == pgUniqueViolation && constraint == "user_identities_user_id_provider_key":
		return oauthErrAlreadyLinked, nil
	case code == pgUniqueViolation: // the same account was linked by someone else a moment ago
		return oauthErrIdentityTaken, nil
	case err != nil:
		return oauthErrFailed, err
	}
	return "", nil
}

// oauthUser finds or creates the devTrack user for a provider profile (see
// the order at the top of this file).
//
// The email only matters in steps 2 and 3, so only they need it verified:
// a linked account signs in on the provider's stable id alone.
func (a *API) oauthUser(ctx context.Context, provider string, prof oauth.Profile) (db.User, error) {
	var user db.User
	err := a.withTx(ctx, func(q *db.Queries) error {
		var err error
		user, err = q.GetUserByIdentity(ctx, db.GetUserByIdentityParams{Provider: provider, Subject: prof.Subject})
		if err == nil || !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		email, emailOK := normalizeEmail(prof.Email)
		if !emailOK || !prof.EmailVerified {
			return errUnverifiedEmail
		}
		user, err = q.GetHumanByEmail(ctx, email)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			name := strings.TrimSpace(prof.Name)
			if name == "" {
				name, _, _ = strings.Cut(email, "@")
			}
			var avatar *string
			if strings.HasPrefix(prof.AvatarURL, "https://") {
				avatar = &prof.AvatarURL
			}
			user, err = q.CreateOAuthHuman(ctx, db.CreateOAuthHumanParams{Email: email, FullName: truncate(name, 100), AvatarUrl: avatar})
			if err != nil {
				return err
			}
			if err := createPersonalWorkspace(ctx, q, user); err != nil {
				return err
			}
		case err != nil:
			return err
		}
		return q.CreateIdentity(ctx, db.CreateIdentityParams{Provider: provider, Subject: prof.Subject, UserID: user.ID, Email: email})
	})
	return user, err
}

// readOAuthFlow returns the flow from the cookie, if it is present and its
// signature checks out.
func (a *API) readOAuthFlow(r *http.Request) (oauthFlow, bool) {
	var flow oauthFlow
	c, err := r.Cookie(oauthCookieName)
	if err != nil {
		return flow, false
	}
	payload, sig, ok := strings.Cut(c.Value, ".")
	if !ok {
		return flow, false
	}
	raw, err1 := base64.RawURLEncoding.DecodeString(payload)
	mac, err2 := base64.RawURLEncoding.DecodeString(sig)
	if err1 != nil || err2 != nil || !hmac.Equal(mac, a.signFlow(raw)) {
		return flow, false
	}
	if json.Unmarshal(raw, &flow) != nil || flow.State == "" || flow.Verifier == "" {
		return flow, false
	}
	flow.Next = safeNext(flow.Next)
	return flow, true
}

func (a *API) clearOAuthCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     oauthCookieName,
		Path:     oauthCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.sess.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// safeNext keeps only same-site paths, so the post-login redirect can't be
// pointed at another site ("//evil.com", "/\evil.com" and full URLs become "/").
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") {
		return "/"
	}
	if strings.HasPrefix(next, "/login") || strings.HasPrefix(next, "/register") || strings.HasPrefix(next, "/auth/") {
		return "/"
	}
	return next
}
