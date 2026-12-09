package handlers

import (
	"net/http"
	"strings"

	"devtrack/internal/auth"
	"devtrack/internal/db"
	"devtrack/internal/httpx"
)

// ListComments handles GET /api/v1/tasks/{id}/comments (oldest first).
func (a *API) ListComments(w http.ResponseWriter, r *http.Request) error {
	t, _, err := a.taskFromPath(r, auth.ActTaskRead)
	if err != nil {
		return err
	}
	rows, err := a.q.ListComments(r.Context(), t.ID)
	if err != nil {
		return err
	}
	out := make([]commentDTO, 0, len(rows))
	for _, c := range rows {
		out = append(out, commentDTO{ID: c.ID, TaskID: c.TaskID, AuthorID: c.UserID, AuthorName: c.FullName,
			AuthorKind: c.Kind, Content: c.Content, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt})
	}
	return httpx.WriteJSON(w, http.StatusOK, out)
}

type createCommentRequest struct {
	Content string `json:"content"`
}

// CreateComment handles POST /api/v1/tasks/{id}/comments. Agents may
// comment too, so they can explain progress or ask questions on a task.
func (a *API) CreateComment(w http.ResponseWriter, r *http.Request) error {
	t, _, err := a.taskFromPath(r, auth.ActCommentCreate)
	if err != nil {
		return err
	}
	var req createCommentRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	v := httpx.Validation{}
	v.Check(strings.TrimSpace(req.Content) != "" && len(req.Content) <= 20_000, "content", "must be 1 to 20000 characters")
	if err := v.Err(); err != nil {
		return err
	}
	c, err := a.q.CreateComment(r.Context(), db.CreateCommentParams{TaskID: t.ID, UserID: principal(r).ID, Content: req.Content})
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusCreated, commentDTO{ID: c.ID, TaskID: c.TaskID, AuthorID: c.UserID,
		Content: c.Content, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt})
}
