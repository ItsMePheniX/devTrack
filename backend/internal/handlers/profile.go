package handlers

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"devtrack/internal/auth"
	"devtrack/internal/db"
	"devtrack/internal/httpx"
)

// The signed-in human's own profile page:
//
//	GET   /me/profile                  details, logins, sessions, assigned work
//	PATCH /me                          name and avatar
//	PUT   /me/password                 change (or first set) the password
//	POST  /me/identities/{provider}    start linking Google/GitHub
//
// Agents have no profile: every route here answers 403 to an API key.

type identityDTO struct {
	Provider string    `json:"provider"`
	Email    string    `json:"email"`
	LinkedAt time.Time `json:"linked_at"`
}

type profileWorkspaceDTO struct {
	Slug     string           `json:"slug"`
	Name     string           `json:"name"`
	Kind     string           `json:"kind"`
	Role     string           `json:"role"`
	Assigned map[string]int64 `json:"assigned"` // task status -> count of tasks assigned to the user
}

type profileResponse struct {
	User           userDTO               `json:"user"`
	HasPassword    bool                  `json:"has_password"`
	Identities     []identityDTO         `json:"identities"`
	ActiveSessions int64                 `json:"active_sessions"`
	Workspaces     []profileWorkspaceDTO `json:"workspaces"`
}

func humanOnly(r *http.Request) (auth.Principal, error) {
	p := principal(r)
	if p.Kind != auth.KindHuman {
		return p, httpx.Forbidden()
	}
	return p, nil
}

// Profile handles GET /api/v1/me/profile.
func (a *API) Profile(w http.ResponseWriter, r *http.Request) error {
	p, err := humanOnly(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	user, err := a.q.GetUserByID(ctx, p.ID)
	if err != nil {
		return err
	}
	ids, err := a.q.ListIdentitiesForUser(ctx, p.ID)
	if err != nil {
		return err
	}
	sessions, err := a.q.CountActiveSessions(ctx, p.ID)
	if err != nil {
		return err
	}
	rows, err := a.q.ListWorkspacesForUser(ctx, p.ID)
	if err != nil {
		return err
	}
	counts, err := a.q.CountAssignedTasks(ctx, p.ID)
	if err != nil {
		return err
	}

	assigned := map[pgtype.UUID]map[string]int64{}
	for _, c := range counts {
		if assigned[c.WorkspaceID] == nil {
			assigned[c.WorkspaceID] = map[string]int64{}
		}
		assigned[c.WorkspaceID][c.Status] = c.N
	}
	res := profileResponse{
		User:           toUser(user),
		HasPassword:    user.PasswordHash != nil,
		Identities:     make([]identityDTO, 0, len(ids)),
		ActiveSessions: sessions,
		Workspaces:     make([]profileWorkspaceDTO, 0, len(rows)),
	}
	for _, i := range ids {
		res.Identities = append(res.Identities, identityDTO{Provider: i.Provider, Email: i.Email, LinkedAt: i.CreatedAt})
	}
	for _, ws := range rows {
		m := assigned[ws.ID]
		if m == nil {
			m = map[string]int64{}
		}
		res.Workspaces = append(res.Workspaces, profileWorkspaceDTO{Slug: ws.Slug, Name: ws.Name, Kind: ws.Kind, Role: ws.Role, Assigned: m})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.WriteJSON(w, http.StatusOK, res)
}

// updateProfileRequest: omitted fields keep their value; avatar_url ""
// removes the avatar.
type updateProfileRequest struct {
	FullName  *string `json:"full_name"`
	AvatarURL *string `json:"avatar_url"`
}

const maxAvatarURLLen = 2048

// UpdateProfile handles PATCH /api/v1/me.
func (a *API) UpdateProfile(w http.ResponseWriter, r *http.Request) error {
	p, err := humanOnly(r)
	if err != nil {
		return err
	}
	var req updateProfileRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	user, err := a.q.GetUserByID(r.Context(), p.ID)
	if err != nil {
		return err
	}
	name, avatar := user.FullName, user.AvatarUrl
	v := httpx.Validation{}
	if req.FullName != nil {
		name = strings.TrimSpace(*req.FullName)
		v.Check(name != "" && len(name) <= 100, "full_name", "must be 1 to 100 characters")
	}
	if req.AvatarURL != nil {
		s := strings.TrimSpace(*req.AvatarURL)
		if s == "" {
			avatar = nil
		} else {
			// https only: the page loads the image, and plain http would be
			// mixed content (and a tracking pixel on an unencrypted channel).
			u, err := url.Parse(s)
			v.Check(err == nil && u.Scheme == "https" && u.Host != "" && len(s) <= maxAvatarURLLen,
				"avatar_url", "must be an https:// image URL")
			avatar = &s
		}
	}
	if err := v.Err(); err != nil {
		return err
	}
	user, err = a.q.UpdateProfile(r.Context(), db.UpdateProfileParams{ID: p.ID, FullName: name, AvatarUrl: avatar})
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, toUser(user))
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// ChangePassword handles PUT /api/v1/me/password. Users who signed up with
// Google/GitHub have no password and set their first one without
// current_password. Every other session is ended, so a password change
// also locks out anyone else who was logged in.
func (a *API) ChangePassword(w http.ResponseWriter, r *http.Request) error {
	p, err := humanOnly(r)
	if err != nil {
		return err
	}
	var req changePasswordRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	user, err := a.q.GetUserByID(r.Context(), p.ID)
	if err != nil {
		return err
	}
	v := httpx.Validation{}
	if user.PasswordHash != nil {
		v.Check(len(req.CurrentPassword) <= auth.MaxPasswordLen && auth.CheckPassword(req.CurrentPassword, *user.PasswordHash),
			"current_password", "is incorrect")
	}
	v.Check(auth.ValidatePassword(req.NewPassword) == nil, "new_password", "must be 8 to 72 bytes")
	if err := v.Err(); err != nil {
		return err
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		return err
	}
	err = a.withTx(r.Context(), func(q *db.Queries) error {
		if _, err := q.SetPassword(r.Context(), db.SetPasswordParams{ID: p.ID, PasswordHash: hash}); err != nil {
			return err
		}
		_, err := q.RevokeOtherUserSessions(r.Context(), db.RevokeOtherUserSessionsParams{UserID: p.ID, KeepID: p.SessionID})
		return err
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// LinkIdentity handles POST /api/v1/me/identities/{provider}. It sets the
// flow cookie and returns the consent URL; the page then navigates there.
// (A plain link can't be used: starting a link must prove who is asking,
// and only this authenticated request can.)
func (a *API) LinkIdentity(w http.ResponseWriter, r *http.Request) error {
	p, err := humanOnly(r)
	if err != nil {
		return err
	}
	prov, ok := a.oauth[r.PathValue("provider")]
	if !ok {
		return httpx.NotFound("sign-in provider")
	}
	consent, err := a.beginOAuth(w, prov, oauthFlow{Next: "/profile", LinkUser: p.ID.String()})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(map[string]string{"url": consent})
}
