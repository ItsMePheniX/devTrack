package handlers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"devtrack/internal/auth"
	"devtrack/internal/db"
	"devtrack/internal/httpx"
	"devtrack/internal/middleware"
)

// ResolvePrincipal implements middleware.Resolver: agent API keys are looked
// up by hash, anything else is verified as a human JWT.
func (a *API) ResolvePrincipal(ctx context.Context, token string) (auth.Principal, error) {
	if auth.IsAgentKey(token) {
		u, err := a.q.GetAgentByKeyHash(ctx, auth.HashAgentKey(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.Principal{}, middleware.ErrBadCredentials
		}
		if err != nil {
			return auth.Principal{}, err
		}
		return auth.Principal{ID: u.ID, Kind: auth.KindAgent}, nil
	}

	userID, sessionID, err := a.tokens.Verify(token)
	if err != nil {
		return auth.Principal{}, middleware.ErrBadCredentials
	}
	uid, ok1 := parseUUID(userID)
	sid, ok2 := parseUUID(sessionID)
	if !ok1 || !ok2 {
		return auth.Principal{}, middleware.ErrBadCredentials
	}
	// The session must still be active: this is what makes logout (and
	// deleting a user) take effect before the token expires.
	u, err := a.q.GetActiveSessionUser(ctx, db.GetActiveSessionUserParams{ID: sid, UserID: uid})
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Principal{}, middleware.ErrBadCredentials
	}
	if err != nil {
		return auth.Principal{}, err
	}
	return auth.Principal{ID: u.ID, Kind: auth.KindHuman, SessionID: sid}, nil
}

type registerRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	FullName string `json:"full_name"`
}

// authResponse is returned by register, login and refresh. Token is the
// short-lived access token; the refresh token travels only in an httpOnly
// cookie, out of reach of page JavaScript.
type authResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	User      userDTO   `json:"user"`
}

// normalizeEmail lowercases and validates an email address.
func normalizeEmail(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s || len(s) > 254 {
		return s, false
	}
	return s, true
}

// Register handles POST /api/v1/auth/register. It creates the user and their
// personal workspace in one transaction, then logs them in.
func (a *API) Register(w http.ResponseWriter, r *http.Request) error {
	var req registerRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	email, emailOK := normalizeEmail(req.Email)
	req.FullName = strings.TrimSpace(req.FullName)

	v := httpx.Validation{}
	v.Check(emailOK, "email", "must be a valid email address")
	v.Check(auth.ValidatePassword(req.Password) == nil, "password", "must be 8 to 72 bytes")
	v.Check(req.FullName != "" && len(req.FullName) <= 100, "full_name", "must be 1 to 100 characters")
	if err := v.Err(); err != nil {
		return err
	}

	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	var user db.User
	err = a.withTx(r.Context(), func(q *db.Queries) error {
		user, err = q.CreateHuman(r.Context(), db.CreateHumanParams{Email: email, PasswordHash: hash, FullName: req.FullName})
		if err != nil {
			return err
		}
		return createPersonalWorkspace(r.Context(), q, user)
	})
	if code, constraint := pgCode(err); code == pgUniqueViolation && constraint == "users_email_key" {
		return httpx.Conflict("email_taken", "an account with this email already exists")
	}
	if err != nil {
		return err
	}
	return a.startSession(w, r, http.StatusCreated, user)
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Login handles POST /api/v1/auth/login. Wrong email and wrong password
// give the same response in about the same time.
func (a *API) Login(w http.ResponseWriter, r *http.Request) error {
	var req loginRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	email, _ := normalizeEmail(req.Email)

	// Every attempt takes a token from this email's failure budget up front
	// (so parallel guesses can't all slip through), and a successful login
	// gives it back. Unknown emails have a budget too, so a 429 doesn't
	// reveal whether an account exists.
	if a.loginFailures != nil {
		if ok, retry := a.loginFailures.Take(email); !ok {
			w.Header().Set("Retry-After", middleware.RetryAfterSeconds(retry))
			return middleware.RateLimited("too many failed sign-in attempts for this account, try again later")
		}
	}

	user, err := a.checkLogin(r.Context(), email, req.Password)
	if err != nil {
		return err
	}
	if a.loginFailures != nil {
		a.loginFailures.Refund(email)
	}
	return a.startSession(w, r, http.StatusOK, user)
}

// checkLogin returns the user if email and password match. Wrong email and
// wrong password return the same error after about the same time.
func (a *API) checkLogin(ctx context.Context, email, password string) (db.User, error) {
	invalid := httpx.Unauthorized("invalid email or password")
	if len(password) > auth.MaxPasswordLen {
		return db.User{}, invalid
	}
	user, err := a.q.GetHumanByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		auth.CheckPassword(password, a.dummyHash)
		return db.User{}, invalid
	}
	if err != nil {
		return db.User{}, err
	}
	if user.PasswordHash == nil || !auth.CheckPassword(password, *user.PasswordHash) {
		return db.User{}, invalid
	}
	return user, nil
}

// Me handles GET /api/v1/me: the caller and the workspaces they belong to.
func (a *API) Me(w http.ResponseWriter, r *http.Request) error {
	p := principal(r)
	user, err := a.q.GetUserByID(r.Context(), p.ID)
	if err != nil {
		return notFoundIfNoRows(err, "user")
	}
	rows, err := a.q.ListWorkspacesForUser(r.Context(), p.ID)
	if err != nil {
		return err
	}
	workspaces := make([]workspaceDTO, 0, len(rows))
	for _, row := range rows {
		workspaces = append(workspaces, workspaceDTO{ID: row.ID, Slug: row.Slug, Name: row.Name, Kind: row.Kind,
			OwnerID: row.OwnerID, Role: row.Role, CreatedAt: row.CreatedAt})
	}
	return httpx.WriteJSON(w, http.StatusOK, map[string]any{"user": toUser(user), "workspaces": workspaces})
}

// truncate cuts s to at most n bytes without splitting a UTF-8 character.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// createPersonalWorkspace gives a new user their own workspace, owned by them.
func createPersonalWorkspace(ctx context.Context, q *db.Queries, user db.User) error {
	email := ""
	if user.Email != nil {
		email = *user.Email
	}
	slug, err := personalSlug(email)
	if err != nil {
		return err
	}
	ws, err := q.CreateWorkspace(ctx, db.CreateWorkspaceParams{
		Slug: slug, Name: truncate(user.FullName, 88) + "'s workspace", Kind: "personal", OwnerID: user.ID,
	})
	if err != nil {
		return err
	}
	return q.AddWorkspaceMember(ctx, db.AddWorkspaceMemberParams{WorkspaceID: ws.ID, UserID: user.ID, Role: "owner"})
}

var nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)

// personalSlug builds a unique-enough slug like "ada-3f9c1a" from an email.
func personalSlug(email string) (string, error) {
	local, _, _ := strings.Cut(email, "@")
	base := strings.Trim(nonSlugChars.ReplaceAllString(local, "-"), "-")
	if len(base) > 30 {
		base = strings.Trim(base[:30], "-")
	}
	if base == "" {
		base = "user"
	}
	b := make([]byte, 3)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base + "-" + hex.EncodeToString(b), nil
}
