package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"devtrack/internal/auth"
	"devtrack/internal/db"
	"devtrack/internal/httpx"
)

var (
	validStatuses   = []string{"TODO", "IN_PROGRESS", "IN_REVIEW", "DONE"}
	validPriorities = []string{"LOW", "MEDIUM", "HIGH", "URGENT"}
	flagPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,29}$`)
)

const maxFlags = 10

// normalizeFlags lowercases, trims and de-duplicates flags (labels such as
// "bug" or "needs-design"), reporting whether they are all valid.
func normalizeFlags(in []string) ([]string, bool) {
	out := make([]string, 0, len(in))
	for _, f := range in {
		f = strings.ToLower(strings.TrimSpace(f))
		if !flagPattern.MatchString(f) {
			return nil, false
		}
		if !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out, len(out) <= maxFlags
}

// optionalUUID distinguishes a missing field, an explicit null (clear the
// value) and a UUID string in PATCH bodies.
type optionalUUID struct {
	Set     bool
	Value   pgtype.UUID // Valid=false means null
	Invalid bool
}

func (o *optionalUUID) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		o.Invalid = true
		return nil
	}
	if err := o.Value.Scan(s); err != nil {
		o.Invalid = true
	}
	return nil
}

// taskFromPath loads {id} plus its project and authorizes action.
func (a *API) taskFromPath(r *http.Request, action auth.Action) (db.Task, db.Project, error) {
	id, err := pathUUID(r, "id", "task")
	if err != nil {
		return db.Task{}, db.Project{}, err
	}
	t, err := a.q.GetTask(r.Context(), id)
	if err != nil {
		return t, db.Project{}, notFoundIfNoRows(err, "task")
	}
	p, err := a.q.GetProject(r.Context(), t.ProjectID)
	if err != nil {
		return t, p, err
	}
	_, err = a.authorize(r.Context(), a.q, principal(r), p.WorkspaceID, action, "task")
	return t, p, err
}

// checkAssignee returns a validation message if userID isn't a member of
// the workspace (humans and agents can both be assignees).
func (a *API) checkAssignee(ctx context.Context, workspaceID, userID pgtype.UUID) (bool, error) {
	if !userID.Valid {
		return true, nil
	}
	_, err := a.q.GetMemberRole(ctx, db.GetMemberRoleParams{WorkspaceID: workspaceID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

type createTaskRequest struct {
	Title          string       `json:"title"`
	Description    string       `json:"description"`
	Priority       string       `json:"priority"`
	Flags          []string     `json:"flags"`
	AssigneeID     optionalUUID `json:"assignee_id"`
	BlockedBy      []string     `json:"blocked_by"`
	EstimatedHours *float64     `json:"estimated_hours"`
	DueDate        *time.Time   `json:"due_date"`
}

// validHours checks a NUMERIC(6,2) hours value.
func validHours(h *float64) bool { return h == nil || (*h >= 0 && *h < 10_000) }

// CreateTask handles POST /api/v1/projects/{id}/tasks. New tasks start in
// the TODO column; blocked_by optionally links existing tasks as blockers.
func (a *API) CreateTask(w http.ResponseWriter, r *http.Request) error {
	p, err := a.projectFromPath(r, auth.ActTaskCreate)
	if err != nil {
		return err
	}
	var req createTaskRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	req.Title = strings.TrimSpace(req.Title)
	req.Priority = strings.ToUpper(req.Priority)
	if req.Priority == "" {
		req.Priority = "MEDIUM"
	}
	flags, flagsOK := normalizeFlags(req.Flags)
	blockers := make([]pgtype.UUID, 0, len(req.BlockedBy))
	blockersOK := true
	for _, s := range req.BlockedBy {
		id, ok := parseUUID(s)
		blockersOK = blockersOK && ok
		blockers = append(blockers, id)
	}
	assigneeOK, err := a.checkAssignee(r.Context(), p.WorkspaceID, req.AssigneeID.Value)
	if err != nil {
		return err
	}

	v := httpx.Validation{}
	v.Check(req.Title != "" && len(req.Title) <= 255, "title", "must be 1 to 255 characters")
	v.Check(len(req.Description) <= 50_000, "description", "must be at most 50000 characters")
	v.Check(slices.Contains(validPriorities, req.Priority), "priority", "must be one of LOW, MEDIUM, HIGH, URGENT")
	v.Check(flagsOK, "flags", "at most 10 flags, each 1-30 lowercase letters, digits, - or _")
	v.Check(!req.AssigneeID.Invalid && assigneeOK, "assignee_id", "must be a member of this workspace")
	v.Check(validHours(req.EstimatedHours), "estimated_hours", "must be between 0 and 9999.99")
	v.Check(blockersOK && len(blockers) <= 50, "blocked_by", "must be a list of up to 50 task IDs")
	if err := v.Err(); err != nil {
		return err
	}

	var task db.Task
	err = a.withTx(r.Context(), func(q *db.Queries) error {
		// Reserving the number row-locks the project, which also serialises
		// this insert with concurrent dependency edits.
		number, err := q.NextTaskNumber(r.Context(), p.ID)
		if err != nil {
			return err
		}
		task, err = q.CreateTask(r.Context(), db.CreateTaskParams{
			ProjectID: p.ID, TaskNumber: number, Title: req.Title, Description: req.Description, Status: "TODO",
			Priority: req.Priority, Flags: flags, AssigneeID: req.AssigneeID.Value, ReporterID: principal(r).ID,
			EstimatedHours: req.EstimatedHours, DueDate: req.DueDate,
		})
		if err != nil {
			return err
		}
		// A brand-new task has no dependents, so these edges can't form a cycle.
		for _, b := range blockers {
			if err := q.AddDependency(r.Context(), db.AddDependencyParams{ProjectID: p.ID, PredecessorID: b, SuccessorID: task.ID}); err != nil {
				return err
			}
		}
		return nil
	})
	switch code, _ := pgCode(err); code {
	case pgForeignKeyViolation:
		return httpx.Validation{"blocked_by": "every blocker must be a task in the same project"}.Err()
	case pgUniqueViolation:
		return httpx.Validation{"blocked_by": "contains duplicates"}.Err()
	}
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusCreated, toTask(task, p.Key, blockers))
}

// GetTask handles GET /api/v1/tasks/{id}.
func (a *API) GetTask(w http.ResponseWriter, r *http.Request) error {
	t, p, err := a.taskFromPath(r, auth.ActTaskRead)
	if err != nil {
		return err
	}
	blockers, err := a.q.ListPredecessors(r.Context(), t.ID)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, toTask(t, p.Key, blockers))
}

type updateTaskRequest struct {
	Version     *int32       `json:"version"`
	Title       *string      `json:"title"`
	Description *string      `json:"description"`
	Status      *string      `json:"status"`
	Priority    *string      `json:"priority"`
	Position    *float64     `json:"position"`
	Flags       []string     `json:"flags"`
	AssigneeID  optionalUUID `json:"assignee_id"`
	// Planning fields. Send null to clear (handled by the *Set flags).
	EstimatedHours optionalFloat `json:"estimated_hours"`
	ActualHours    optionalFloat `json:"actual_hours"`
	DueDate        optionalTime  `json:"due_date"`
}

// UpdateTask handles PATCH /api/v1/tasks/{id}: edit fields and/or move the
// card (status + position). The client must send the version it last read;
// if someone else changed the task since, the update is refused with 409
// so changes are never silently overwritten (optimistic concurrency).
//
// A task can only leave TODO once all of its blockers are done.
func (a *API) UpdateTask(w http.ResponseWriter, r *http.Request) error {
	t, p, err := a.taskFromPath(r, auth.ActTaskUpdate)
	if err != nil {
		return err
	}
	var req updateTaskRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	if req.Version == nil {
		return httpx.Validation{"version": "is required (send the version you last read)"}.Err()
	}

	oldStatus := t.Status
	if req.Title != nil {
		t.Title = strings.TrimSpace(*req.Title)
	}
	if req.Description != nil {
		t.Description = *req.Description
	}
	if req.Status != nil {
		t.Status = strings.ToUpper(*req.Status)
	}
	if req.Priority != nil {
		t.Priority = strings.ToUpper(*req.Priority)
	}
	if req.EstimatedHours.Set {
		t.EstimatedHours = req.EstimatedHours.Value
	}
	if req.ActualHours.Set {
		t.ActualHours = req.ActualHours.Value
	}
	if req.DueDate.Set {
		t.DueDate = req.DueDate.Value
	}
	flagsOK := true
	if req.Flags != nil {
		t.Flags, flagsOK = normalizeFlags(req.Flags)
	}
	assigneeOK := true
	if req.AssigneeID.Set && !req.AssigneeID.Invalid {
		t.AssigneeID = req.AssigneeID.Value
		if assigneeOK, err = a.checkAssignee(r.Context(), p.WorkspaceID, t.AssigneeID); err != nil {
			return err
		}
	}

	v := httpx.Validation{}
	v.Check(t.Title != "" && len(t.Title) <= 255, "title", "must be 1 to 255 characters")
	v.Check(len(t.Description) <= 50_000, "description", "must be at most 50000 characters")
	v.Check(slices.Contains(validStatuses, t.Status), "status", "must be one of TODO, IN_PROGRESS, IN_REVIEW, DONE")
	v.Check(slices.Contains(validPriorities, t.Priority), "priority", "must be one of LOW, MEDIUM, HIGH, URGENT")
	v.Check(validHours(t.EstimatedHours), "estimated_hours", "must be between 0 and 9999.99")
	v.Check(validHours(t.ActualHours), "actual_hours", "must be between 0 and 9999.99")
	v.Check(flagsOK, "flags", "at most 10 flags, each 1-30 lowercase letters, digits, - or _")
	v.Check(!req.AssigneeID.Invalid && assigneeOK, "assignee_id", "must be a member of this workspace")
	if err := v.Err(); err != nil {
		return err
	}

	if t.Status != oldStatus && t.Status != "TODO" {
		open, err := a.q.CountOpenBlockers(r.Context(), t.ID)
		if err != nil {
			return err
		}
		if open > 0 {
			return httpx.Conflict("task_blocked", "this task has blockers that are not done yet")
		}
	}
	switch {
	case req.Position != nil:
		t.Position = *req.Position
	case t.Status != oldStatus:
		// Moved to another column without a position: append at the bottom.
		if t.Position, err = a.q.NextPosition(r.Context(), db.NextPositionParams{ProjectID: t.ProjectID, Status: t.Status}); err != nil {
			return err
		}
	}

	updated, err := a.q.UpdateTask(r.Context(), db.UpdateTaskParams{
		Title: t.Title, Description: t.Description, Status: t.Status, Priority: t.Priority, Position: t.Position,
		Flags: t.Flags, AssigneeID: t.AssigneeID, EstimatedHours: t.EstimatedHours, ActualHours: t.ActualHours,
		DueDate: t.DueDate, ID: t.ID, Version: *req.Version,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.Conflict("version_conflict", "the task was changed by someone else; reload it and try again")
	}
	if err != nil {
		return err
	}
	blockers, err := a.q.ListPredecessors(r.Context(), t.ID)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, toTask(updated, p.Key, blockers))
}

// DeleteTask handles DELETE /api/v1/tasks/{id}. Its dependency edges and
// agent jobs go with it (ON DELETE CASCADE).
func (a *API) DeleteTask(w http.ResponseWriter, r *http.Request) error {
	t, _, err := a.taskFromPath(r, auth.ActTaskDelete)
	if err != nil {
		return err
	}
	if _, err := a.q.DeleteTask(r.Context(), t.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type addDependencyRequest struct {
	BlockerID string `json:"blocker_id"`
}

// AddDependency handles POST /api/v1/tasks/{id}/dependencies: task {id} is
// blocked by blocker_id. Edges that would create a cycle are rejected.
//
// Concurrency: two requests could each add one half of a cycle (A->B and
// B->A) and both pass the check if run in parallel. Taking the project row
// lock first makes DAG edits in one project run one at a time.
func (a *API) AddDependency(w http.ResponseWriter, r *http.Request) error {
	t, p, err := a.taskFromPath(r, auth.ActDependencyWrite)
	if err != nil {
		return err
	}
	var req addDependencyRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	blockerID, ok := parseUUID(req.BlockerID)
	if !ok {
		return httpx.Validation{"blocker_id": "must be a task ID"}.Err()
	}
	if blockerID == t.ID {
		return httpx.Validation{"blocker_id": "a task can't block itself"}.Err()
	}

	err = a.withTx(r.Context(), func(q *db.Queries) error {
		if err := q.LockProject(r.Context(), p.ID); err != nil {
			return err
		}
		blocker, err := q.GetTask(r.Context(), blockerID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && blocker.ProjectID != p.ID) {
			return httpx.Validation{"blocker_id": "must be a task in the same project"}.Err()
		}
		if err != nil {
			return err
		}
		// New edge blocker -> t closes a cycle iff t already reaches blocker.
		cycle, err := q.PathExists(r.Context(), db.PathExistsParams{FromID: t.ID, ToID: blockerID})
		if err != nil {
			return err
		}
		if cycle {
			return httpx.Conflict("dependency_cycle", "this dependency would create a cycle")
		}
		return q.AddDependency(r.Context(), db.AddDependencyParams{ProjectID: p.ID, PredecessorID: blockerID, SuccessorID: t.ID})
	})
	if code, _ := pgCode(err); code == pgUniqueViolation {
		return httpx.Conflict("dependency_exists", "this dependency already exists")
	}
	if err != nil {
		return err
	}
	blockers, err := a.q.ListPredecessors(r.Context(), t.ID)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusCreated, toTask(t, p.Key, blockers))
}

// RemoveDependency handles DELETE /api/v1/tasks/{id}/dependencies/{blockerID}.
func (a *API) RemoveDependency(w http.ResponseWriter, r *http.Request) error {
	t, _, err := a.taskFromPath(r, auth.ActDependencyWrite)
	if err != nil {
		return err
	}
	blockerID, err := pathUUID(r, "blockerID", "dependency")
	if err != nil {
		return err
	}
	n, err := a.q.RemoveDependency(r.Context(), db.RemoveDependencyParams{PredecessorID: blockerID, SuccessorID: t.ID})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("dependency")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// optionalFloat and optionalTime are like optionalUUID: they tell "field
// absent" apart from "null" (clear it) in PATCH bodies.
type optionalFloat struct {
	Set   bool
	Value *float64
}

func (o *optionalFloat) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	return json.Unmarshal(b, &o.Value)
}

type optionalTime struct {
	Set   bool
	Value *time.Time
}

func (o *optionalTime) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	return json.Unmarshal(b, &o.Value)
}
