package handlers

import (
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"devtrack/internal/db"
)

// Response shapes. Database rows are never encoded directly, so columns
// like password_hash and api_key_hash can't leak by accident.
// pgtype.UUID encodes as a JSON string, or null when not set.

type userDTO struct {
	ID        pgtype.UUID `json:"id"`
	Kind      string      `json:"kind"`
	Email     *string     `json:"email,omitempty"`
	FullName  string      `json:"full_name"`
	AvatarURL *string     `json:"avatar_url,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
}

func toUser(u db.User) userDTO {
	return userDTO{ID: u.ID, Kind: u.Kind, Email: u.Email, FullName: u.FullName, AvatarURL: u.AvatarUrl, CreatedAt: u.CreatedAt}
}

type workspaceDTO struct {
	ID        pgtype.UUID `json:"id"`
	Slug      string      `json:"slug"`
	Name      string      `json:"name"`
	Kind      string      `json:"kind"`
	OwnerID   pgtype.UUID `json:"owner_id"`
	Role      string      `json:"role,omitempty"` // the caller's role
	CreatedAt time.Time   `json:"created_at"`
}

func toWorkspace(w db.Workspace, role string) workspaceDTO {
	return workspaceDTO{ID: w.ID, Slug: w.Slug, Name: w.Name, Kind: w.Kind, OwnerID: w.OwnerID, Role: role, CreatedAt: w.CreatedAt}
}

type memberDTO struct {
	UserID   pgtype.UUID `json:"user_id"`
	Kind     string      `json:"kind"`
	Email    *string     `json:"email,omitempty"`
	FullName string      `json:"full_name"`
	Role     string      `json:"role"`
	JoinedAt time.Time   `json:"joined_at"`
}

type projectDTO struct {
	ID          pgtype.UUID `json:"id"`
	WorkspaceID pgtype.UUID `json:"workspace_id"`
	Key         string      `json:"key"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	OwnerID     pgtype.UUID `json:"owner_id"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

func toProject(p db.Project) projectDTO {
	return projectDTO{ID: p.ID, WorkspaceID: p.WorkspaceID, Key: p.Key, Name: p.Name, Description: p.Description,
		OwnerID: p.OwnerID, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
}

type taskDTO struct {
	ID          pgtype.UUID   `json:"id"`
	ProjectID   pgtype.UUID   `json:"project_id"`
	Key         string        `json:"key"` // e.g. "API-12"
	Number      int32         `json:"number"`
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Status      string        `json:"status"`
	Priority    string        `json:"priority"`
	Position    float64       `json:"position"`
	Flags       []string      `json:"flags"`
	AssigneeID  pgtype.UUID   `json:"assignee_id"`
	ReporterID  pgtype.UUID   `json:"reporter_id"`
	BlockedBy   []pgtype.UUID `json:"blocked_by"`
	// Planning fields from the original schema.
	EstimatedHours *float64   `json:"estimated_hours"`
	ActualHours    *float64   `json:"actual_hours"`
	DueDate        *time.Time `json:"due_date"`
	Version        int32      `json:"version"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func toTask(t db.Task, projectKey string, blockedBy []pgtype.UUID) taskDTO {
	if blockedBy == nil {
		blockedBy = []pgtype.UUID{}
	}
	flags := t.Flags
	if flags == nil {
		flags = []string{}
	}
	return taskDTO{
		ID: t.ID, ProjectID: t.ProjectID, Key: fmt.Sprintf("%s-%d", projectKey, t.TaskNumber), Number: t.TaskNumber,
		Title: t.Title, Description: t.Description, Status: t.Status, Priority: t.Priority, Position: t.Position,
		Flags: flags, AssigneeID: t.AssigneeID, ReporterID: t.ReporterID, BlockedBy: blockedBy,
		EstimatedHours: t.EstimatedHours, ActualHours: t.ActualHours, DueDate: t.DueDate, Version: t.Version, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}

type jobDTO struct {
	ID             pgtype.UUID `json:"id"`
	ProjectID      pgtype.UUID `json:"project_id"`
	TaskID         pgtype.UUID `json:"task_id"`
	AgentID        pgtype.UUID `json:"agent_id"`
	RequestedBy    pgtype.UUID `json:"requested_by"`
	Rules          string      `json:"rules"`
	Status         string      `json:"status"`
	Result         *string     `json:"result"`
	ReviewNote     *string     `json:"review_note"`
	Attempts       int32       `json:"attempts"`
	MaxAttempts    int32       `json:"max_attempts"`
	LeaseExpiresAt *time.Time  `json:"lease_expires_at"`
	CreatedAt      time.Time   `json:"created_at"`
	UpdatedAt      time.Time   `json:"updated_at"`
}

func toJob(j db.AgentJob) jobDTO {
	return jobDTO{ID: j.ID, ProjectID: j.ProjectID, TaskID: j.TaskID, AgentID: j.AgentID, RequestedBy: j.RequestedBy,
		Rules: j.Rules, Status: j.Status, Result: j.Result, ReviewNote: j.ReviewNote, Attempts: j.Attempts,
		MaxAttempts: j.MaxAttempts, LeaseExpiresAt: j.LeaseExpiresAt, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt}
}

// blockersByTask groups dependency rows by the blocked (successor) task.
func blockersByTask(rows []db.ListProjectDependenciesRow) map[[16]byte][]pgtype.UUID {
	m := make(map[[16]byte][]pgtype.UUID)
	for _, r := range rows {
		m[r.SuccessorID.Bytes] = append(m[r.SuccessorID.Bytes], r.PredecessorID)
	}
	return m
}

type commentDTO struct {
	ID         pgtype.UUID `json:"id"`
	TaskID     pgtype.UUID `json:"task_id"`
	AuthorID   pgtype.UUID `json:"author_id"`
	AuthorName string      `json:"author_name,omitempty"`
	AuthorKind string      `json:"author_kind,omitempty"`
	Content    string      `json:"content"`
	CreatedAt  time.Time   `json:"created_at"`
	UpdatedAt  time.Time   `json:"updated_at"`
}
