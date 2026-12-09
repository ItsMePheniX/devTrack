// Package oauth signs users in with Google and GitHub.
//
// Flow (authorization code with PKCE):
//
//	browser -> /auth/oauth/{p}/start    -> provider consent screen
//	provider -> /auth/oauth/{p}/callback?code&state
//	backend: code -> access token -> profile (stable id + verified email)
//
// This package only knows how to talk to the providers. Turning a profile
// into a devTrack account lives in the handlers.
package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/endpoints"
)

// Profile is what devTrack needs from a provider account.
type Profile struct {
	Subject       string // the provider's stable user id; never changes
	Email         string
	EmailVerified bool
	Name          string
	AvatarURL     string
}

// Provider is one configured sign-in provider.
type Provider struct {
	Name     string // "google" or "github"; also the URL segment
	Config   oauth2.Config
	AuthOpts []oauth2.AuthCodeOption // extra parameters for the consent URL

	apiBase string
	fetch   func(ctx context.Context, p *Provider, c *http.Client) (Profile, error)
}

// Profile loads the signed-in user's profile with the access token.
func (p *Provider) Profile(ctx context.Context, tok *oauth2.Token) (Profile, error) {
	return p.fetch(ctx, p, p.Config.Client(ctx, tok))
}

// WithURLs points the provider at other servers. Tests use it to stand in
// a fake provider; authURL and tokenURL replace the OAuth endpoints and
// apiBase replaces the profile API host.
func (p *Provider) WithURLs(authURL, tokenURL, apiBase string) *Provider {
	p.Config.Endpoint = oauth2.Endpoint{AuthURL: authURL, TokenURL: tokenURL, AuthStyle: oauth2.AuthStyleInParams}
	p.apiBase = apiBase
	return p
}

// Google returns the Google provider. redirectURL is the full callback URL
// registered in the Google Cloud console.
func Google(clientID, clientSecret, redirectURL string) *Provider {
	return &Provider{
		Name: "google",
		Config: oauth2.Config{
			ClientID: clientID, ClientSecret: clientSecret, RedirectURL: redirectURL,
			Endpoint: endpoints.Google,
			Scopes:   []string{"openid", "email", "profile"},
		},
		// Let people with several Google accounts pick one every time.
		AuthOpts: []oauth2.AuthCodeOption{oauth2.SetAuthURLParam("prompt", "select_account")},
		apiBase:  "https://openidconnect.googleapis.com",
		fetch:    googleProfile,
	}
}

// GitHub returns the GitHub provider. redirectURL is the callback URL set
// on the GitHub OAuth app.
func GitHub(clientID, clientSecret, redirectURL string) *Provider {
	return &Provider{
		Name: "github",
		Config: oauth2.Config{
			ClientID: clientID, ClientSecret: clientSecret, RedirectURL: redirectURL,
			Endpoint: endpoints.GitHub,
			// user:email lists private addresses too, with their verified flag.
			Scopes: []string{"read:user", "user:email"},
		},
		apiBase: "https://api.github.com",
		fetch:   githubProfile,
	}
}

func googleProfile(ctx context.Context, p *Provider, c *http.Client) (Profile, error) {
	var u struct {
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		Picture       string `json:"picture"`
	}
	if err := getJSON(ctx, c, p.apiBase+"/v1/userinfo", &u); err != nil {
		return Profile{}, err
	}
	return Profile{Subject: u.Sub, Email: u.Email, EmailVerified: u.EmailVerified, Name: u.Name, AvatarURL: u.Picture}, nil
}

func githubProfile(ctx context.Context, p *Provider, c *http.Client) (Profile, error) {
	var u struct {
		ID        int64  `json:"id"`
		Login     string `json:"login"`
		Name      string `json:"name"`
		AvatarURL string `json:"avatar_url"`
	}
	if err := getJSON(ctx, c, p.apiBase+"/user", &u); err != nil {
		return Profile{}, err
	}
	// The public profile email may be empty or unverified; the primary
	// address from /user/emails is the one GitHub vouches for.
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := getJSON(ctx, c, p.apiBase+"/user/emails", &emails); err != nil {
		return Profile{}, err
	}
	prof := Profile{Name: u.Name, AvatarURL: u.AvatarURL}
	if u.ID != 0 {
		prof.Subject = strconv.FormatInt(u.ID, 10)
	}
	if prof.Name == "" {
		prof.Name = u.Login
	}
	for _, e := range emails {
		if e.Primary {
			prof.Email, prof.EmailVerified = e.Email, e.Verified
		}
	}
	return prof, nil
}

// maxBody caps provider responses; profiles are a few hundred bytes.
const maxBody = 1 << 20

func getJSON(ctx context.Context, c *http.Client, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: status %d", url, res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(out); err != nil {
		return errors.Join(fmt.Errorf("GET %s: decode", url), err)
	}
	return nil
}
