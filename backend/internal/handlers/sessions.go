package handlers

import (
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"devtrack/internal/auth"
	"devtrack/internal/db"
	"devtrack/internal/httpx"
	"devtrack/internal/middleware"
)

// Human login sessions.
//
//	login/register -> access token (JSON, ~15 min) + refresh token (cookie)
//	access token expired -> POST /auth/refresh -> new access token, and the
//	                        refresh token is replaced (rotation)
//	POST /auth/logout     -> this session ends now; its access tokens stop
//	                        working on the next request
//	POST /auth/logout-all -> every session of the user ends
//
// The refresh cookie is httpOnly (page scripts can't read it, so XSS can't
// steal it), SameSite=Strict (other sites can't make the browser send it)
// and scoped to /api/v1/auth (not sent with ordinary API calls).
const (
	refreshCookieName = "devtrack_refresh"
	refreshCookiePath = "/api/v1/auth"

	// refreshLeeway covers two browser tabs refreshing at the same moment:
	// the second one presents the token the first just replaced. Inside this
	// window that is treated as a race, not as theft.
	refreshLeeway = 10 * time.Second
)

// startSession creates a session for user, sets the refresh cookie and
// writes the access token.
func (a *API) startSession(w http.ResponseWriter, r *http.Request, status int, user db.User) error {
	s, err := a.newSession(w, r, user)
	if err != nil {
		return err
	}
	return a.writeAccessToken(w, status, user, s.ID)
}

// newSession creates a session for user and sets the refresh cookie. OAuth
// sign-in stops here: the browser is redirected, and the page it lands on
// trades the cookie for an access token with POST /auth/refresh.
func (a *API) newSession(w http.ResponseWriter, r *http.Request, user db.User) (db.AuthSession, error) {
	token, hash, err := auth.NewRefreshToken()
	if err != nil {
		return db.AuthSession{}, err
	}
	s, err := a.q.CreateSession(r.Context(), db.CreateSessionParams{
		UserID:      user.ID,
		RefreshHash: hash,
		UserAgent:   truncate(r.UserAgent(), 255),
		ExpiresAt:   time.Now().Add(a.sess.RefreshTTL),
	})
	if err != nil {
		return db.AuthSession{}, err
	}
	a.setRefreshCookie(w, token, s.ExpiresAt)
	return s, nil
}

func (a *API) writeAccessToken(w http.ResponseWriter, status int, user db.User, sessionID pgtype.UUID) error {
	token, exp, err := a.tokens.Issue(user.ID.String(), sessionID.String())
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.WriteJSON(w, status, authResponse{Token: token, ExpiresAt: exp, User: toUser(user)})
}

func (a *API) setRefreshCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     refreshCookieName,
		Value:    token,
		Path:     refreshCookiePath,
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   a.sess.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (a *API) clearRefreshCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     refreshCookieName,
		Path:     refreshCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.sess.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

// refreshHash returns the hash of the request's refresh cookie, or nil.
func refreshHash(r *http.Request) []byte {
	c, err := r.Cookie(refreshCookieName)
	if err != nil {
		return nil
	}
	return auth.HashRefreshToken(c.Value)
}

type refreshOutcome int

const (
	refreshRotated refreshOutcome = iota // normal case: new refresh token issued
	refreshRace                          // concurrent refresh: access token only
	refreshDead                          // unknown, expired or revoked
	refreshReused                        // old token used again: session revoked
)

// Refresh handles POST /api/v1/auth/refresh. It reads the refresh cookie,
// replaces it with a new one and returns a new access token.
func (a *API) Refresh(w http.ResponseWriter, r *http.Request) error {
	invalid := httpx.Unauthorized("session expired or ended; log in again")
	hash := refreshHash(r)
	if hash == nil {
		a.clearRefreshCookie(w)
		return invalid
	}

	var (
		sess     db.LockSessionByRefreshHashRow
		newToken string
		outcome  refreshOutcome
	)
	err := a.withTx(r.Context(), func(q *db.Queries) error {
		var err error
		sess, err = q.LockSessionByRefreshHash(r.Context(), hash)
		if errors.Is(err, pgx.ErrNoRows) {
			outcome = refreshDead
			return nil
		}
		if err != nil {
			return err
		}
		switch {
		case sess.RevokedAt != nil || !sess.ExpiresAt.After(time.Now()):
			outcome = refreshDead
		case !sess.IsCurrent && time.Since(sess.RotatedAt) <= refreshLeeway:
			outcome = refreshRace
		case !sess.IsCurrent:
			// A replaced token came back after the leeway: someone else has
			// a copy. End the session so neither copy works any more.
			outcome = refreshReused
			_, err = q.RevokeSession(r.Context(), sess.ID)
			return err
		default:
			var newHash []byte
			if newToken, newHash, err = auth.NewRefreshToken(); err != nil {
				return err
			}
			outcome = refreshRotated
			return q.RotateSession(r.Context(), db.RotateSessionParams{ID: sess.ID, RefreshHash: newHash})
		}
		return nil
	})
	if err != nil {
		return err
	}

	switch outcome {
	case refreshReused:
		a.log.WarnContext(r.Context(), "refresh token reused; session revoked",
			"session_id", sess.ID.String(), "user_id", sess.UserID.String())
		fallthrough
	case refreshDead:
		a.clearRefreshCookie(w)
		return invalid
	}

	user, err := a.q.GetUserByID(r.Context(), sess.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		a.clearRefreshCookie(w)
		return invalid
	}
	if err != nil {
		return err
	}
	if outcome == refreshRotated {
		a.setRefreshCookie(w, newToken, sess.ExpiresAt)
	}
	// On a race the browser keeps the cookie the other request just set.
	return a.writeAccessToken(w, http.StatusOK, user, sess.ID)
}

// Logout handles POST /api/v1/auth/logout. It ends the session named by the
// refresh cookie and/or the bearer access token, clears the cookie and
// always answers 204, so clients can call it even with an expired token.
func (a *API) Logout(w http.ResponseWriter, r *http.Request) error {
	if hash := refreshHash(r); hash != nil {
		if _, err := a.q.RevokeSessionByRefreshHash(r.Context(), hash); err != nil {
			return err
		}
	}
	if token, ok := middleware.BearerToken(r); ok && !auth.IsAgentKey(token) {
		if _, sessionID, err := a.tokens.Verify(token); err == nil {
			if sid, ok := parseUUID(sessionID); ok {
				if _, err := a.q.RevokeSession(r.Context(), sid); err != nil {
					return err
				}
			}
		}
	}
	a.clearRefreshCookie(w)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// LogoutAll handles POST /api/v1/auth/logout-all: ends every session of the
// caller, on every device (for example after a lost laptop).
func (a *API) LogoutAll(w http.ResponseWriter, r *http.Request) error {
	p := principal(r)
	if p.Kind != auth.KindHuman {
		return httpx.Forbidden()
	}
	if _, err := a.q.RevokeUserSessions(r.Context(), p.ID); err != nil {
		return err
	}
	a.clearRefreshCookie(w)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
