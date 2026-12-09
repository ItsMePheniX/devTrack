package handlers

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"devtrack/internal/auth"
	"devtrack/internal/dag"
	"devtrack/internal/db"
	"devtrack/internal/httpx"
)

var projectKeyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)

// projectFromPath loads {id} and authorizes action in its workspace.
func (a *API) projectFromPath(r *http.Request, action auth.Action) (db.Project, error) {
	id, err := pathUUID(r, "id", "project")
	if err != nil {
		return db.Project{}, err
	}
	return a.loadProject(r, id, action)
}

func (a *API) loadProject(r *http.Request, id pgtype.UUID, action auth.Action) (db.Project, error) {
	p, err := a.q.GetProject(r.Context(), id)
	if err != nil {
		return p, notFoundIfNoRows(err, "project")
	}
	_, err = a.authorize(r.Context(), a.q, principal(r), p.WorkspaceID, action, "project")
	return p, err
}

// ListProjects handles GET /api/v1/workspaces/{slug}/projects.
func (a *API) ListProjects(w http.ResponseWriter, r *http.Request) error {
	ws, _, err := a.workspaceFromPath(r, auth.ActProjectRead)
	if err != nil {
		return err
	}
	rows, err := a.q.ListProjects(r.Context(), ws.ID)
	if err != nil {
		return err
	}
	out := make([]projectDTO, 0, len(rows))
	for _, p := range rows {
		out = append(out, toProject(p))
	}
	return httpx.WriteJSON(w, http.StatusOK, out)
}

type createProjectRequest struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// CreateProject handles POST /api/v1/workspaces/{slug}/projects.
func (a *API) CreateProject(w http.ResponseWriter, r *http.Request) error {
	ws, _, err := a.workspaceFromPath(r, auth.ActProjectCreate)
	if err != nil {
		return err
	}
	var req createProjectRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	req.Key = strings.ToUpper(strings.TrimSpace(req.Key))
	req.Name = strings.TrimSpace(req.Name)
	v := httpx.Validation{}
	v.Check(projectKeyPattern.MatchString(req.Key), "key", "must be 2-10 letters or digits, starting with a letter (e.g. API)")
	v.Check(req.Name != "" && len(req.Name) <= 100, "name", "must be 1 to 100 characters")
	v.Check(len(req.Description) <= 10_000, "description", "must be at most 10000 characters")
	if err := v.Err(); err != nil {
		return err
	}

	p, err := a.q.CreateProject(r.Context(), db.CreateProjectParams{
		WorkspaceID: ws.ID, Key: req.Key, Name: req.Name, Description: req.Description, OwnerID: principal(r).ID,
	})
	if code, _ := pgCode(err); code == pgUniqueViolation {
		return httpx.Conflict("key_taken", "a project with this key already exists in the workspace")
	}
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusCreated, toProject(p))
}

// GetProject handles GET /api/v1/projects/{id}.
func (a *API) GetProject(w http.ResponseWriter, r *http.Request) error {
	p, err := a.projectFromPath(r, auth.ActProjectRead)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, toProject(p))
}

type updateProjectRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
}

// UpdateProject handles PATCH /api/v1/projects/{id}. The key is immutable
// because task keys (API-12) are derived from it.
func (a *API) UpdateProject(w http.ResponseWriter, r *http.Request) error {
	p, err := a.projectFromPath(r, auth.ActProjectUpdate)
	if err != nil {
		return err
	}
	var req updateProjectRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	if req.Name != nil {
		p.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		p.Description = *req.Description
	}
	v := httpx.Validation{}
	v.Check(p.Name != "" && len(p.Name) <= 100, "name", "must be 1 to 100 characters")
	v.Check(len(p.Description) <= 10_000, "description", "must be at most 10000 characters")
	if err := v.Err(); err != nil {
		return err
	}
	updated, err := a.q.UpdateProject(r.Context(), db.UpdateProjectParams{Name: p.Name, Description: p.Description, ID: p.ID})
	if err != nil {
		return notFoundIfNoRows(err, "project")
	}
	return httpx.WriteJSON(w, http.StatusOK, toProject(updated))
}

// DeleteProject handles DELETE /api/v1/projects/{id}. Tasks, dependencies
// and jobs are removed by ON DELETE CASCADE.
func (a *API) DeleteProject(w http.ResponseWriter, r *http.Request) error {
	p, err := a.projectFromPath(r, auth.ActProjectDelete)
	if err != nil {
		return err
	}
	if _, err := a.q.DeleteProject(r.Context(), p.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// boardColumns is the fixed kanban column order.
var boardColumns = []string{"TODO", "IN_PROGRESS", "IN_REVIEW", "DONE"}

type boardColumn struct {
	Status string    `json:"status"`
	Tasks  []taskDTO `json:"tasks"`
}

// Board handles GET /api/v1/projects/{id}/board: tasks grouped into kanban
// columns, each sorted by position.
func (a *API) Board(w http.ResponseWriter, r *http.Request) error {
	p, err := a.projectFromPath(r, auth.ActTaskRead)
	if err != nil {
		return err
	}
	tasks, err := a.q.ListTasksByProject(r.Context(), p.ID)
	if err != nil {
		return err
	}
	deps, err := a.q.ListProjectDependencies(r.Context(), p.ID)
	if err != nil {
		return err
	}
	blockers := blockersByTask(deps)

	byStatus := make(map[string][]taskDTO, len(boardColumns))
	for _, t := range tasks { // already ordered by status, position
		byStatus[t.Status] = append(byStatus[t.Status], toTask(t, p.Key, blockers[t.ID.Bytes]))
	}
	columns := make([]boardColumn, 0, len(boardColumns))
	for _, s := range boardColumns {
		col := byStatus[s]
		if col == nil {
			col = []taskDTO{}
		}
		columns = append(columns, boardColumn{Status: s, Tasks: col})
	}
	return httpx.WriteJSON(w, http.StatusOK, map[string]any{"project": toProject(p), "columns": columns})
}

type graphNode struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Level  int    `json:"level"`
}

type graphEdge struct {
	Blocker string `json:"blocker_id"`
	Blocked string `json:"blocked_id"`
}

// Graph handles GET /api/v1/projects/{id}/graph: the dependency DAG with a
// topological work order, the "wave" level of each task, and the tasks that
// are ready to start now (all blockers done).
func (a *API) Graph(w http.ResponseWriter, r *http.Request) error {
	p, err := a.projectFromPath(r, auth.ActTaskRead)
	if err != nil {
		return err
	}
	tasks, err := a.q.ListTasksByProject(r.Context(), p.ID)
	if err != nil {
		return err
	}
	deps, err := a.q.ListProjectDependencies(r.Context(), p.ID)
	if err != nil {
		return err
	}

	ids := make([]string, len(tasks))
	byID := make(map[string]db.Task, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID.String()
		byID[ids[i]] = t
	}
	edges := make([]dag.Edge, len(deps))
	outEdges := make([]graphEdge, len(deps))
	for i, d := range deps {
		edges[i] = dag.Edge{Blocker: d.PredecessorID.String(), Blocked: d.SuccessorID.String()}
		outEdges[i] = graphEdge{Blocker: edges[i].Blocker, Blocked: edges[i].Blocked}
	}

	analysis, err := dag.Analyze(ids, edges)
	if err != nil {
		return err // a cycle here means a bug in the write path
	}

	nodes := make([]graphNode, 0, len(ids))
	for _, id := range analysis.Order {
		t := byID[id]
		nodes = append(nodes, graphNode{ID: id, Key: toTask(t, p.Key, nil).Key, Title: t.Title, Status: t.Status, Level: analysis.Level[id]})
	}
	ready := analysis.Ready(func(id string) bool { return byID[id].Status == "DONE" })
	if ready == nil {
		ready = []string{}
	}
	return httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"nodes": nodes, // in topological order
		"edges": outEdges,
		"ready": ready,
	})
}
