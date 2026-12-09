package handlers

import (
	"net/http"

	"devtrack/internal/middleware"
)

// Routes registers every endpoint on a new ServeMux (Go 1.22+ patterns:
// "METHOD /path/{param}"). The mux answers 405 for a known path with the
// wrong method and 404 for unknown paths on its own.
func (a *API) Routes() *http.ServeMux {
	mux := http.NewServeMux()

	authed := middleware.Authenticate(a.log, a.ResolvePrincipal)
	idem := middleware.Idempotency(a.log, a.q)
	// protect: authenticated endpoint. create: authenticated POST that
	// creates something and honours Idempotency-Key.
	protect := func(fn func(http.ResponseWriter, *http.Request) error) http.Handler {
		return authed(a.h(fn))
	}
	create := func(fn func(http.ResponseWriter, *http.Request) error) http.Handler {
		return authed(idem(a.h(fn)))
	}
	// signIn: unauthenticated endpoint that can create a session, so a
	// target for password guessing and account spam; rate-limited per IP.
	signIn := func(fn func(http.ResponseWriter, *http.Request) error) http.Handler {
		if a.authPerIP == nil {
			return a.h(fn)
		}
		return middleware.RateLimit(a.authPerIP, middleware.ClientIP)(a.h(fn))
	}

	// Probes
	mux.HandleFunc("GET /health", HealthCheck)
	mux.Handle("GET /ready", a.h(a.Ready))

	// Auth
	mux.Handle("POST /api/v1/auth/register", signIn(a.Register))
	mux.Handle("POST /api/v1/auth/login", signIn(a.Login))
	mux.Handle("POST /api/v1/auth/refresh", signIn(a.Refresh))
	mux.Handle("POST /api/v1/auth/logout", a.h(a.Logout))
	mux.Handle("POST /api/v1/auth/logout-all", protect(a.LogoutAll))
	mux.Handle("GET /api/v1/auth/providers", a.h(a.OAuthProviders))
	mux.Handle("GET /api/v1/auth/oauth/{provider}/start", signIn(a.OAuthStart))
	mux.Handle("GET /api/v1/auth/oauth/{provider}/callback", signIn(a.OAuthCallback))
	mux.Handle("GET /api/v1/me", protect(a.Me))
	mux.Handle("GET /api/v1/me/profile", protect(a.Profile))
	mux.Handle("PATCH /api/v1/me", protect(a.UpdateProfile))
	mux.Handle("PUT /api/v1/me/password", protect(a.ChangePassword))
	mux.Handle("POST /api/v1/me/identities/{provider}", protect(a.LinkIdentity))

	// Workspaces, members, agents
	mux.Handle("GET /api/v1/workspaces", protect(a.ListWorkspaces))
	mux.Handle("POST /api/v1/workspaces", create(a.CreateWorkspace))
	mux.Handle("GET /api/v1/workspaces/{slug}", protect(a.GetWorkspace))
	mux.Handle("GET /api/v1/workspaces/{slug}/members", protect(a.ListMembers))
	mux.Handle("POST /api/v1/workspaces/{slug}/members", protect(a.AddMember))
	mux.Handle("DELETE /api/v1/workspaces/{slug}/members/{userID}", protect(a.RemoveMember))
	mux.Handle("POST /api/v1/workspaces/{slug}/agents", create(a.CreateAgent))
	mux.Handle("POST /api/v1/workspaces/{slug}/agents/{agentID}/rotate-key", protect(a.RotateAgentKey))

	// Projects, kanban board, dependency graph
	mux.Handle("GET /api/v1/workspaces/{slug}/projects", protect(a.ListProjects))
	mux.Handle("POST /api/v1/workspaces/{slug}/projects", create(a.CreateProject))
	mux.Handle("GET /api/v1/projects/{id}", protect(a.GetProject))
	mux.Handle("PATCH /api/v1/projects/{id}", protect(a.UpdateProject))
	mux.Handle("DELETE /api/v1/projects/{id}", protect(a.DeleteProject))
	mux.Handle("GET /api/v1/projects/{id}/board", protect(a.Board))
	mux.Handle("GET /api/v1/projects/{id}/graph", protect(a.Graph))
	mux.Handle("GET /api/v1/projects/{id}/agent-jobs", protect(a.ListJobs))

	// Tasks and dependencies
	mux.Handle("POST /api/v1/projects/{id}/tasks", create(a.CreateTask))
	mux.Handle("GET /api/v1/tasks/{id}", protect(a.GetTask))
	mux.Handle("PATCH /api/v1/tasks/{id}", protect(a.UpdateTask))
	mux.Handle("DELETE /api/v1/tasks/{id}", protect(a.DeleteTask))
	mux.Handle("GET /api/v1/tasks/{id}/comments", protect(a.ListComments))
	mux.Handle("POST /api/v1/tasks/{id}/comments", create(a.CreateComment))
	mux.Handle("POST /api/v1/tasks/{id}/dependencies", protect(a.AddDependency))
	mux.Handle("DELETE /api/v1/tasks/{id}/dependencies/{blockerID}", protect(a.RemoveDependency))

	// Agent jobs: human side
	mux.Handle("POST /api/v1/tasks/{id}/agent-jobs", create(a.CreateJob))
	mux.Handle("GET /api/v1/agent-jobs/{id}", protect(a.GetJob))
	mux.Handle("POST /api/v1/agent-jobs/{id}/review", protect(a.ReviewJob))
	mux.Handle("POST /api/v1/agent-jobs/{id}/cancel", protect(a.CancelJob))

	// Agent jobs: agent side (authenticated with an agent API key)
	mux.Handle("POST /api/v1/agent/jobs/claim", protect(a.ClaimJob))
	mux.Handle("POST /api/v1/agent/jobs/{id}/heartbeat", protect(a.Heartbeat))
	mux.Handle("POST /api/v1/agent/jobs/{id}/result", protect(a.ReportResult))

	return mux
}
