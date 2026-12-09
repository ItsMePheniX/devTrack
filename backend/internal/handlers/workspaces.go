package handlers

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"devtrack/internal/auth"
	"devtrack/internal/db"
	"devtrack/internal/httpx"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$`)

// workspaceFromPath loads {slug} and authorizes action on it.
func (a *API) workspaceFromPath(r *http.Request, action auth.Action) (db.Workspace, string, error) {
	ws, err := a.q.GetWorkspaceBySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		return ws, "", notFoundIfNoRows(err, "workspace")
	}
	role, err := a.authorize(r.Context(), a.q, principal(r), ws.ID, action, "workspace")
	return ws, role, err
}

// ListWorkspaces handles GET /api/v1/workspaces.
func (a *API) ListWorkspaces(w http.ResponseWriter, r *http.Request) error {
	rows, err := a.q.ListWorkspacesForUser(r.Context(), principal(r).ID)
	if err != nil {
		return err
	}
	out := make([]workspaceDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, workspaceDTO{ID: row.ID, Slug: row.Slug, Name: row.Name, Kind: row.Kind,
			OwnerID: row.OwnerID, Role: row.Role, CreatedAt: row.CreatedAt})
	}
	return httpx.WriteJSON(w, http.StatusOK, out)
}

type createWorkspaceRequest struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// CreateWorkspace handles POST /api/v1/workspaces (team workspaces only;
// personal ones are created at registration). Only humans may do this.
func (a *API) CreateWorkspace(w http.ResponseWriter, r *http.Request) error {
	p := principal(r)
	if p.Kind != auth.KindHuman {
		return httpx.Forbidden()
	}
	var req createWorkspaceRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	req.Slug = strings.ToLower(strings.TrimSpace(req.Slug))
	req.Name = strings.TrimSpace(req.Name)
	v := httpx.Validation{}
	v.Check(slugPattern.MatchString(req.Slug), "slug", "must be 3-40 lowercase letters, digits or dashes, not starting or ending with a dash")
	v.Check(req.Name != "" && len(req.Name) <= 100, "name", "must be 1 to 100 characters")
	if err := v.Err(); err != nil {
		return err
	}

	var ws db.Workspace
	err := a.withTx(r.Context(), func(q *db.Queries) error {
		var err error
		ws, err = q.CreateWorkspace(r.Context(), db.CreateWorkspaceParams{Slug: req.Slug, Name: req.Name, Kind: "team", OwnerID: p.ID})
		if err != nil {
			return err
		}
		return q.AddWorkspaceMember(r.Context(), db.AddWorkspaceMemberParams{WorkspaceID: ws.ID, UserID: p.ID, Role: "owner"})
	})
	if code, _ := pgCode(err); code == pgUniqueViolation {
		return httpx.Conflict("slug_taken", "a workspace with this slug already exists")
	}
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusCreated, toWorkspace(ws, "owner"))
}

// GetWorkspace handles GET /api/v1/workspaces/{slug}.
func (a *API) GetWorkspace(w http.ResponseWriter, r *http.Request) error {
	ws, role, err := a.workspaceFromPath(r, auth.ActWorkspaceRead)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, toWorkspace(ws, role))
}

// ListMembers handles GET /api/v1/workspaces/{slug}/members.
func (a *API) ListMembers(w http.ResponseWriter, r *http.Request) error {
	ws, _, err := a.workspaceFromPath(r, auth.ActWorkspaceRead)
	if err != nil {
		return err
	}
	rows, err := a.q.ListWorkspaceMembers(r.Context(), ws.ID)
	if err != nil {
		return err
	}
	out := make([]memberDTO, 0, len(rows))
	for _, m := range rows {
		out = append(out, memberDTO{UserID: m.ID, Kind: m.Kind, Email: m.Email, FullName: m.FullName, Role: m.Role, JoinedAt: m.JoinedAt})
	}
	return httpx.WriteJSON(w, http.StatusOK, out)
}

type addMemberRequest struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

// AddMember handles POST /api/v1/workspaces/{slug}/members: adds an existing
// human user by email as admin or member. Personal workspaces stay solo.
func (a *API) AddMember(w http.ResponseWriter, r *http.Request) error {
	ws, _, err := a.workspaceFromPath(r, auth.ActWorkspaceManage)
	if err != nil {
		return err
	}
	if ws.Kind == "personal" {
		return httpx.Conflict("personal_workspace", "personal workspaces can't have other human members; create a team workspace")
	}
	var req addMemberRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	email, ok := normalizeEmail(req.Email)
	v := httpx.Validation{}
	v.Check(ok, "email", "must be a valid email address")
	v.Check(req.Role == "admin" || req.Role == "member", "role", `must be "admin" or "member"`)
	if err := v.Err(); err != nil {
		return err
	}

	user, err := a.q.GetHumanByEmail(r.Context(), email)
	if err != nil {
		return notFoundIfNoRows(err, "user")
	}
	err = a.q.AddWorkspaceMember(r.Context(), db.AddWorkspaceMemberParams{WorkspaceID: ws.ID, UserID: user.ID, Role: req.Role})
	if code, _ := pgCode(err); code == pgUniqueViolation {
		return httpx.Conflict("already_member", "this user is already a member")
	}
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusCreated, memberDTO{UserID: user.ID, Kind: user.Kind, Email: user.Email,
		FullName: user.FullName, Role: req.Role})
}

// RemoveMember handles DELETE /api/v1/workspaces/{slug}/members/{userID}.
// The owner can't be removed. Removing an agent revokes its access too.
func (a *API) RemoveMember(w http.ResponseWriter, r *http.Request) error {
	ws, _, err := a.workspaceFromPath(r, auth.ActWorkspaceManage)
	if err != nil {
		return err
	}
	userID, err := pathUUID(r, "userID", "member")
	if err != nil {
		return err
	}
	n, err := a.q.RemoveWorkspaceMember(r.Context(), db.RemoveWorkspaceMemberParams{WorkspaceID: ws.ID, UserID: userID})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("member (or member is the owner)")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type createAgentRequest struct {
	Name string `json:"name"`
}

type agentKeyResponse struct {
	Agent  userDTO `json:"agent"`
	APIKey string  `json:"api_key"`
	Note   string  `json:"note"`
}

const agentKeyNote = "Store this key now; it is not shown again. Send it as 'Authorization: Bearer <key>'."

// CreateAgent handles POST /api/v1/workspaces/{slug}/agents. It creates an
// agent principal that belongs to this workspace and returns its API key.
func (a *API) CreateAgent(w http.ResponseWriter, r *http.Request) error {
	ws, _, err := a.workspaceFromPath(r, auth.ActWorkspaceManage)
	if err != nil {
		return err
	}
	var req createAgentRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	req.Name = strings.TrimSpace(req.Name)
	v := httpx.Validation{}
	v.Check(req.Name != "" && len(req.Name) <= 100, "name", "must be 1 to 100 characters")
	if err := v.Err(); err != nil {
		return err
	}

	key, hash, err := auth.NewAgentKey()
	if err != nil {
		return err
	}
	var agent db.User
	err = a.withTx(r.Context(), func(q *db.Queries) error {
		var err error
		agent, err = q.CreateAgent(r.Context(), db.CreateAgentParams{FullName: req.Name, ApiKeyHash: hash, CreatedBy: principal(r).ID})
		if err != nil {
			return err
		}
		return q.AddWorkspaceMember(r.Context(), db.AddWorkspaceMemberParams{WorkspaceID: ws.ID, UserID: agent.ID, Role: "agent"})
	})
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusCreated, agentKeyResponse{Agent: toUser(agent), APIKey: key, Note: agentKeyNote})
}

// RotateAgentKey handles POST /api/v1/workspaces/{slug}/agents/{agentID}/rotate-key.
// The old key stops working immediately.
func (a *API) RotateAgentKey(w http.ResponseWriter, r *http.Request) error {
	ws, _, err := a.workspaceFromPath(r, auth.ActWorkspaceManage)
	if err != nil {
		return err
	}
	agentID, err := pathUUID(r, "agentID", "agent")
	if err != nil {
		return err
	}
	if err := a.requireAgentInWorkspace(r, ws.ID, agentID); err != nil {
		return err
	}
	key, hash, err := auth.NewAgentKey()
	if err != nil {
		return err
	}
	if _, err := a.q.SetAgentKeyHash(r.Context(), db.SetAgentKeyHashParams{ApiKeyHash: hash, ID: agentID}); err != nil {
		return err
	}
	agent, err := a.q.GetUserByID(r.Context(), agentID)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, agentKeyResponse{Agent: toUser(agent), APIKey: key, Note: agentKeyNote})
}

// requireAgentInWorkspace returns 404 unless agentID is an agent member of ws.
func (a *API) requireAgentInWorkspace(r *http.Request, workspaceID, agentID pgtype.UUID) error {
	role, err := a.q.GetMemberRole(r.Context(), db.GetMemberRoleParams{WorkspaceID: workspaceID, UserID: agentID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && role != "agent") {
		return httpx.NotFound("agent")
	}
	return err
}
