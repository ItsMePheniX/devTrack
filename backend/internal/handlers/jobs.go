package handlers

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"devtrack/internal/auth"
	"devtrack/internal/db"
	"devtrack/internal/httpx"
)

// Agent job flow (human in the loop):
//
//	human: POST /tasks/{id}/agent-jobs          -> job queued, task assigned to agent
//	agent: POST /agent/jobs/claim               -> job running (leased), task in_progress
//	agent: POST /agent/jobs/{id}/heartbeat      -> lease extended
//	agent: POST /agent/jobs/{id}/result         -> job awaiting_review, task in_review
//	                                               (or retried / failed on failure)
//	human: POST /agent-jobs/{id}/review         -> approve: task done
//	                                               reject: task back to todo, unassigned
//	                                               request_changes: job queued again
//
// Agents pull work instead of having it pushed to them, so a slow agent is
// never flooded (backpressure); queue and concurrency caps add hard limits.

var openJobStatuses = []string{"queued", "running", "awaiting_review"}

// jobFromPath loads {id} and authorizes action in the job's workspace.
// Agents may only see jobs assigned to them.
func (a *API) jobFromPath(r *http.Request, action auth.Action) (db.AgentJob, db.Project, error) {
	id, err := pathUUID(r, "id", "job")
	if err != nil {
		return db.AgentJob{}, db.Project{}, err
	}
	j, err := a.q.GetJob(r.Context(), id)
	if err != nil {
		return j, db.Project{}, notFoundIfNoRows(err, "job")
	}
	p, err := a.q.GetProject(r.Context(), j.ProjectID)
	if err != nil {
		return j, p, err
	}
	caller := principal(r)
	if _, err := a.authorize(r.Context(), a.q, caller, p.WorkspaceID, action, "job"); err != nil {
		return j, p, err
	}
	if caller.Kind == auth.KindAgent && j.AgentID != caller.ID {
		return j, p, httpx.NotFound("job")
	}
	return j, p, nil
}

type createJobRequest struct {
	AgentID     string `json:"agent_id"`
	Rules       string `json:"rules"`
	MaxAttempts *int32 `json:"max_attempts"`
}

// CreateJob handles POST /api/v1/tasks/{id}/agent-jobs: the "drag the card
// onto an agent" action, with optional custom rules for the agent.
func (a *API) CreateJob(w http.ResponseWriter, r *http.Request) error {
	t, p, err := a.taskFromPath(r, auth.ActJobCreate)
	if err != nil {
		return err
	}
	var req createJobRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	agentID, agentOK := parseUUID(req.AgentID)
	maxAttempts := int32(a.queue.MaxAttempts)
	if req.MaxAttempts != nil {
		maxAttempts = *req.MaxAttempts
	}
	v := httpx.Validation{}
	v.Check(agentOK, "agent_id", "must be an agent ID")
	v.Check(len(req.Rules) <= 10_000, "rules", "must be at most 10000 characters")
	v.Check(maxAttempts >= 1 && maxAttempts <= 10, "max_attempts", "must be between 1 and 10")
	if err := v.Err(); err != nil {
		return err
	}
	if err := a.requireAgentInWorkspace(r, p.WorkspaceID, agentID); err != nil {
		var apiErr *httpx.Error
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
			return httpx.Validation{"agent_id": "must be an agent in this workspace"}.Err()
		}
		return err
	}
	if t.Status == "DONE" {
		return httpx.Conflict("task_done", "this task is already done")
	}
	open, err := a.q.CountOpenBlockers(r.Context(), t.ID)
	if err != nil {
		return err
	}
	if open > 0 {
		return httpx.Conflict("task_blocked", "this task has blockers that are not done yet")
	}

	// Backpressure: refuse new work for an agent whose queue is full, and
	// tell the client when to try again, instead of growing the queue forever.
	queued, err := a.q.CountJobsForAgent(r.Context(), db.CountJobsForAgentParams{AgentID: agentID, Status: "queued"})
	if err != nil {
		return err
	}
	if queued >= int64(a.queue.QueueLimit) {
		w.Header().Set("Retry-After", "30")
		return httpx.TooManyRequests("this agent's queue is full; try again later or pick another agent")
	}

	var job db.AgentJob
	err = a.withTx(r.Context(), func(q *db.Queries) error {
		if _, err := q.GetTaskForUpdate(r.Context(), t.ID); err != nil {
			return err
		}
		job, err = q.CreateJob(r.Context(), db.CreateJobParams{
			ProjectID: p.ID, TaskID: t.ID, AgentID: agentID, RequestedBy: principal(r).ID,
			Rules: req.Rules, MaxAttempts: maxAttempts,
		})
		if err != nil {
			return err
		}
		return q.SetTaskWorkflow(r.Context(), db.SetTaskWorkflowParams{Status: t.Status, AssigneeID: agentID, ID: t.ID})
	})
	if code, constraint := pgCode(err); code == pgUniqueViolation && constraint == "agent_jobs_one_open_per_task" {
		return httpx.Conflict("job_already_open", "this task already has an open agent job")
	}
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusCreated, toJob(job))
}

// ListJobs handles GET /api/v1/projects/{id}/agent-jobs?status=...
func (a *API) ListJobs(w http.ResponseWriter, r *http.Request) error {
	p, err := a.projectFromPath(r, auth.ActJobRead)
	if err != nil {
		return err
	}
	var status *string
	if s := r.URL.Query().Get("status"); s != "" {
		status = &s
	}
	jobs, err := a.q.ListJobsByProject(r.Context(), db.ListJobsByProjectParams{ProjectID: p.ID, Status: status})
	if err != nil {
		return err
	}
	out := make([]jobDTO, 0, len(jobs))
	for _, j := range jobs {
		if caller := principal(r); caller.Kind == auth.KindAgent && j.AgentID != caller.ID {
			continue
		}
		out = append(out, toJob(j))
	}
	return httpx.WriteJSON(w, http.StatusOK, out)
}

// GetJob handles GET /api/v1/agent-jobs/{id}.
func (a *API) GetJob(w http.ResponseWriter, r *http.Request) error {
	j, _, err := a.jobFromPath(r, auth.ActJobRead)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, toJob(j))
}

type reviewRequest struct {
	Decision string `json:"decision"`
	Note     string `json:"note"`
}

// ReviewJob handles POST /api/v1/agent-jobs/{id}/review. Only humans can
// review (Cedar forbids agents), which is the human-in-the-loop gate.
func (a *API) ReviewJob(w http.ResponseWriter, r *http.Request) error {
	j, _, err := a.jobFromPath(r, auth.ActJobReview)
	if err != nil {
		return err
	}
	var req reviewRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	v := httpx.Validation{}
	v.Check(slices.Contains([]string{"approve", "reject", "request_changes"}, req.Decision), "decision",
		"must be approve, reject or request_changes")
	v.Check(len(req.Note) <= 10_000, "note", "must be at most 10000 characters")
	v.Check(req.Decision != "request_changes" || strings.TrimSpace(req.Note) != "", "note",
		"is required when requesting changes, so the agent knows what to fix")
	if err := v.Err(); err != nil {
		return err
	}

	var note *string
	if req.Note != "" {
		note = &req.Note
	}
	var updated db.AgentJob
	err = a.withTx(r.Context(), func(q *db.Queries) error {
		cur, err := q.GetJobForUpdate(r.Context(), j.ID)
		if err != nil {
			return err
		}
		if cur.Status != "awaiting_review" {
			return httpx.Conflict("invalid_state", "only jobs awaiting review can be reviewed (status is "+cur.Status+")")
		}
		var jobStatus, taskStatus string
		assignee := cur.AgentID
		switch req.Decision {
		case "approve":
			jobStatus, taskStatus = "approved", "DONE"
		case "reject":
			jobStatus, taskStatus, assignee = "rejected", "TODO", pgtype.UUID{}
		case "request_changes":
			jobStatus, taskStatus = "queued", "IN_PROGRESS"
		}
		updated, err = q.SetJobStatus(r.Context(), db.SetJobStatusParams{Status: jobStatus, ReviewNote: note, ID: cur.ID})
		if err != nil {
			return err
		}
		return q.SetTaskWorkflow(r.Context(), db.SetTaskWorkflowParams{Status: taskStatus, AssigneeID: assignee, ID: cur.TaskID})
	})
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, toJob(updated))
}

// CancelJob handles POST /api/v1/agent-jobs/{id}/cancel. The task goes back
// to TODO, unassigned. A running agent finds out on its next heartbeat.
func (a *API) CancelJob(w http.ResponseWriter, r *http.Request) error {
	j, _, err := a.jobFromPath(r, auth.ActJobCancel)
	if err != nil {
		return err
	}
	var updated db.AgentJob
	err = a.withTx(r.Context(), func(q *db.Queries) error {
		cur, err := q.GetJobForUpdate(r.Context(), j.ID)
		if err != nil {
			return err
		}
		if !slices.Contains(openJobStatuses, cur.Status) {
			return httpx.Conflict("invalid_state", "only open jobs can be cancelled (status is "+cur.Status+")")
		}
		updated, err = q.SetJobStatus(r.Context(), db.SetJobStatusParams{Status: "cancelled", ReviewNote: cur.ReviewNote, ID: cur.ID})
		if err != nil {
			return err
		}
		return q.SetTaskWorkflow(r.Context(), db.SetTaskWorkflowParams{Status: "TODO", AssigneeID: pgtype.UUID{}, ID: cur.TaskID})
	})
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, toJob(updated))
}

// ---- Agent-facing endpoints -------------------------------------------

type claimResponse struct {
	Job     jobDTO     `json:"job"`
	Task    taskDTO    `json:"task"`
	Project projectDTO `json:"project"`
}

// ClaimJob handles POST /api/v1/agent/jobs/claim. It leases the agent's
// oldest queued job, or returns 204 when there is nothing to do.
func (a *API) ClaimJob(w http.ResponseWriter, r *http.Request) error {
	caller := principal(r)
	if caller.Kind != auth.KindAgent {
		return httpx.Forbidden()
	}
	running, err := a.q.CountJobsForAgent(r.Context(), db.CountJobsForAgentParams{AgentID: caller.ID, Status: "running"})
	if err != nil {
		return err
	}
	if running >= int64(a.queue.MaxRunning) {
		w.Header().Set("Retry-After", "10")
		return httpx.TooManyRequests("finish or report a running job before claiming another")
	}

	var resp claimResponse
	err = a.withTx(r.Context(), func(q *db.Queries) error {
		job, err := q.ClaimNextJob(r.Context(), db.ClaimNextJobParams{
			LeaseSeconds: a.queue.LeaseDuration.Seconds(), AgentID: caller.ID,
		})
		if err != nil {
			return err // pgx.ErrNoRows: nothing queued
		}
		p, err := q.GetProject(r.Context(), job.ProjectID)
		if err != nil {
			return err
		}
		// Rolls back the claim if the agent has since lost access.
		if _, err := a.authorize(r.Context(), q, caller, p.WorkspaceID, auth.ActJobClaim, "job"); err != nil {
			return err
		}
		if err := q.SetTaskWorkflow(r.Context(), db.SetTaskWorkflowParams{Status: "IN_PROGRESS", AssigneeID: caller.ID, ID: job.TaskID}); err != nil {
			return err
		}
		task, err := q.GetTask(r.Context(), job.TaskID)
		if err != nil {
			return err
		}
		blockers, err := q.ListPredecessors(r.Context(), task.ID)
		if err != nil {
			return err
		}
		resp = claimResponse{Job: toJob(job), Task: toTask(task, p.Key, blockers), Project: toProject(p)}
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, resp)
}

// Heartbeat handles POST /api/v1/agent/jobs/{id}/heartbeat. Agents call it
// periodically while working; if they stop (crash, network loss) the lease
// expires and the reaper requeues the job.
func (a *API) Heartbeat(w http.ResponseWriter, r *http.Request) error {
	j, _, err := a.jobFromPath(r, auth.ActJobReport)
	if err != nil {
		return err
	}
	updated, err := a.q.ExtendLease(r.Context(), db.ExtendLeaseParams{
		LeaseSeconds: a.queue.LeaseDuration.Seconds(), ID: j.ID, AgentID: principal(r).ID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.Conflict("lease_lost", "this job is no longer running for you (cancelled or lease expired); stop working on it")
	}
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, toJob(updated))
}

type resultRequest struct {
	Outcome string `json:"outcome"`
	Output  string `json:"output"`
}

// ReportResult handles POST /api/v1/agent/jobs/{id}/result.
// success: the work goes to a human for review.
// failure: retried while attempts remain, otherwise the job fails and the
// task returns to TODO.
func (a *API) ReportResult(w http.ResponseWriter, r *http.Request) error {
	j, _, err := a.jobFromPath(r, auth.ActJobReport)
	if err != nil {
		return err
	}
	var req resultRequest
	if err := httpx.ReadJSON(w, r, &req); err != nil {
		return err
	}
	v := httpx.Validation{}
	v.Check(req.Outcome == "success" || req.Outcome == "failure", "outcome", `must be "success" or "failure"`)
	v.Check(len(req.Output) <= 200_000, "output", "must be at most 200000 characters")
	if err := v.Err(); err != nil {
		return err
	}

	var updated db.AgentJob
	err = a.withTx(r.Context(), func(q *db.Queries) error {
		cur, err := q.GetJobForUpdate(r.Context(), j.ID)
		if err != nil {
			return err
		}
		jobStatus, taskStatus, assignee := "awaiting_review", "IN_REVIEW", cur.AgentID
		if req.Outcome == "failure" {
			if cur.Attempts < cur.MaxAttempts {
				jobStatus, taskStatus = "queued", "IN_PROGRESS"
			} else {
				jobStatus, taskStatus, assignee = "failed", "TODO", pgtype.UUID{}
			}
		}
		output := req.Output
		updated, err = q.FinishJob(r.Context(), db.FinishJobParams{Status: jobStatus, Result: &output, ID: cur.ID, AgentID: principal(r).ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Conflict("lease_lost", "this job is no longer running for you (cancelled or lease expired)")
		}
		if err != nil {
			return err
		}
		return q.SetTaskWorkflow(r.Context(), db.SetTaskWorkflowParams{Status: taskStatus, AssigneeID: assignee, ID: cur.TaskID})
	})
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, toJob(updated))
}

// ---- Background maintenance -------------------------------------------

// RunMaintenance runs housekeeping every interval until ctx is cancelled:
// requeue jobs whose lease expired, and drop old idempotency keys.
func (a *API) RunMaintenance(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.MaintainOnce(ctx)
		}
	}
}

// MaintainOnce runs one housekeeping pass (exported for tests).
func (a *API) MaintainOnce(ctx context.Context) {
	var reaped []db.ReapExpiredLeasesRow
	err := a.withTx(ctx, func(q *db.Queries) error {
		var err error
		reaped, err = q.ReapExpiredLeases(ctx)
		if err != nil {
			return err
		}
		for _, row := range reaped {
			if row.Status == "failed" {
				if err := q.SetTaskWorkflow(ctx, db.SetTaskWorkflowParams{Status: "TODO", AssigneeID: pgtype.UUID{}, ID: row.TaskID}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		a.log.ErrorContext(ctx, "reap expired leases", "err", err)
	} else if len(reaped) > 0 {
		a.log.InfoContext(ctx, "reaped expired job leases", "count", len(reaped))
	}

	if n, err := a.q.DeleteExpiredIdempotencyKeys(ctx); err != nil {
		a.log.ErrorContext(ctx, "delete expired idempotency keys", "err", err)
	} else if n > 0 {
		a.log.InfoContext(ctx, "deleted expired idempotency keys", "count", strconv.FormatInt(n, 10))
	}

	if n, err := a.q.DeleteDeadSessions(ctx); err != nil {
		a.log.ErrorContext(ctx, "delete dead sessions", "err", err)
	} else if n > 0 {
		a.log.InfoContext(ctx, "deleted dead login sessions", "count", strconv.FormatInt(n, 10))
	}
}
