package handlers_test

// End-to-end tests: real HTTP requests through the full middleware chain to
// a real Postgres. Run them with
//
//	make test        (from the repo root)
//
// which starts a throwaway Postgres in Podman and sets TEST_DATABASE_URL.
// Each test also uses its own schema, so tests never see each other's data.
// Without TEST_DATABASE_URL (plain "go test ./...") these tests are skipped.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"devtrack/internal/auth"
	"devtrack/internal/db"
	"devtrack/internal/handlers"
	"devtrack/internal/middleware"
)

type testEnv struct {
	t    *testing.T
	srv  *httptest.Server
	api  *handlers.API
	pool *pgxpool.Pool
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	return newEnvWith(t, nil)
}

// newEnvWith is newEnv with a hook to configure the API before its routes
// are built (for settings that are off by default, like rate limits).
func newEnvWith(t *testing.T, setup func(*handlers.API)) *testEnv {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping database tests")
	}
	ctx := context.Background()
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	schema := "test_" + hex.EncodeToString(b)

	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})

	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	log := testLogger()
	if err := db.Migrate(ctx, pool, log); err != nil {
		t.Fatal(err)
	}
	authz, err := auth.NewAuthorizer()
	if err != nil {
		t.Fatal(err)
	}
	api, err := handlers.New(pool, authz, auth.NewTokenIssuer(strings.Repeat("k", 32), time.Hour), log, handlers.QueueSettings{
		LeaseDuration: time.Minute, QueueLimit: 2, MaxRunning: 1, MaxAttempts: 2,
	}, handlers.SessionSettings{RefreshTTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if setup != nil {
		setup(api)
	}
	h := middleware.Chain(api.Routes(), middleware.RequestID, middleware.Recover(log))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &testEnv{t: t, srv: srv, api: api, pool: pool}
}

// testLogger discards logs unless TEST_LOG is set (useful when a test
// gets an unexpected 500).
func testLogger() *slog.Logger {
	var w io.Writer = io.Discard
	if os.Getenv("TEST_LOG") != "" {
		w = os.Stderr
	}
	return slog.New(slog.NewTextHandler(w, nil))
}

type resp struct {
	status int
	header http.Header
	body   map[string]any
	raw    []byte
}

// do sends a JSON request. headers is optional "Key: value" pairs.
func (e *testEnv) do(method, path, token string, body any, headers ...string) resp {
	e.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, h := range headers {
		k, v, _ := strings.Cut(h, ": ")
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := resp{status: res.StatusCode, header: res.Header, raw: raw}
	_ = json.Unmarshal(raw, &out.body)
	return out
}

// must fails the test unless the response has the wanted status.
func (e *testEnv) must(want int, r resp) resp {
	e.t.Helper()
	if r.status != want {
		e.t.Fatalf("status %d, want %d; body: %s", r.status, want, r.raw)
	}
	return r
}

func str(m map[string]any, keys ...string) string {
	var cur any = m
	for _, k := range keys {
		cur = cur.(map[string]any)[k]
	}
	s, _ := cur.(string)
	return s
}

func errCode(r resp) string { return str(r.body, "error", "code") }

// register creates a user and returns their token and personal workspace slug.
func (e *testEnv) register(email string) (token, slug string) {
	e.t.Helper()
	r := e.must(201, e.do("POST", "/api/v1/auth/register", "", map[string]any{
		"email": email, "password": "password123", "full_name": "Test " + email,
	}))
	token = str(r.body, "token")
	me := e.must(200, e.do("GET", "/api/v1/me", token, nil))
	ws := me.body["workspaces"].([]any)[0].(map[string]any)
	return token, ws["slug"].(string)
}

func TestAuthFlow(t *testing.T) {
	e := newEnv(t)
	e.register("ada@example.com")

	r := e.do("POST", "/api/v1/auth/register", "", map[string]any{
		"email": "ADA@example.com", "password": "password123", "full_name": "dup",
	})
	if r.status != 409 || errCode(r) != "email_taken" {
		t.Fatalf("duplicate email (case-insensitive): %d %s", r.status, r.raw)
	}

	r = e.do("POST", "/api/v1/auth/register", "", map[string]any{"email": "nope", "password": "x", "full_name": ""})
	if r.status != 422 {
		t.Fatalf("invalid register: %d %s", r.status, r.raw)
	}

	e.must(200, e.do("POST", "/api/v1/auth/login", "", map[string]any{"email": "ada@example.com", "password": "password123"}))
	bad := e.must(401, e.do("POST", "/api/v1/auth/login", "", map[string]any{"email": "ada@example.com", "password": "wrong-password"}))
	unknown := e.must(401, e.do("POST", "/api/v1/auth/login", "", map[string]any{"email": "ghost@example.com", "password": "wrong-password"}))
	if string(bad.raw) != string(unknown.raw) {
		t.Fatal("wrong password and unknown email must look identical")
	}

	e.must(401, e.do("GET", "/api/v1/me", "", nil))
	e.must(401, e.do("GET", "/api/v1/me", "garbage", nil))
	e.must(401, e.do("GET", "/api/v1/me", "dta_not-a-real-key", nil))
}

func TestAuthRateLimits(t *testing.T) {
	e := newEnvWith(t, func(api *handlers.API) {
		// Hour-long windows: bcrypt under -race is slow enough that a
		// per-minute bucket would refill during the test.
		api.SetAuthRateLimits(middleware.NewLimiter(8, time.Hour), middleware.NewLimiter(3, time.Hour))
	})
	e.register("ada@example.com") // 1 request from this IP
	login := func(password string) resp {
		return e.do("POST", "/api/v1/auth/login", "", map[string]any{"email": "ada@example.com", "password": password})
	}

	// Successful logins don't count towards the per-account failure limit.
	for range 2 {
		e.must(200, login("password123"))
	}
	for range 3 {
		e.must(401, login("wrong-password"))
	}
	r := login("password123")
	if r.status != 429 || errCode(r) != "rate_limited" || r.header.Get("Retry-After") == "" {
		t.Fatalf("login after 3 failures: %d %s (Retry-After %q)", r.status, r.raw, r.header.Get("Retry-After"))
	}
	// Another account from the same IP is unaffected by ada's failures.
	e.must(401, e.do("POST", "/api/v1/auth/login", "", map[string]any{"email": "ghost@example.com", "password": "wrong-password"}))

	// That was request 8 from this IP; the 9th to any auth endpoint is refused.
	r = e.do("POST", "/api/v1/auth/refresh", "", nil)
	if r.status != 429 || errCode(r) != "rate_limited" {
		t.Fatalf("9th auth request from one IP: %d %s", r.status, r.raw)
	}
	// Endpoints outside auth are not limited.
	e.must(200, e.do("GET", "/health", "", nil))
}

func TestTenantIsolation(t *testing.T) {
	e := newEnv(t)
	ada, adaWS := e.register("ada@example.com")
	bob, _ := e.register("bob@example.com")

	p := e.must(201, e.do("POST", "/api/v1/workspaces/"+adaWS+"/projects", ada, map[string]any{"key": "api", "name": "API"}))
	if str(p.body, "key") != "API" {
		t.Fatalf("key not normalised: %s", p.raw)
	}
	pid := str(p.body, "id")

	// Bob can't see Ada's workspace or project: 404, not 403.
	e.must(404, e.do("GET", "/api/v1/workspaces/"+adaWS, bob, nil))
	e.must(404, e.do("GET", "/api/v1/projects/"+pid, bob, nil))
	e.must(404, e.do("POST", "/api/v1/projects/"+pid+"/tasks", bob, map[string]any{"title": "x"}))
}

func TestTeamRoles(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.register("owner@example.com")
	member, _ := e.register("member@example.com")

	e.must(201, e.do("POST", "/api/v1/workspaces", owner, map[string]any{"slug": "acme", "name": "Acme"}))
	r := e.do("POST", "/api/v1/workspaces", owner, map[string]any{"slug": "acme", "name": "Again"})
	if r.status != 409 {
		t.Fatalf("duplicate slug: %d", r.status)
	}
	e.must(201, e.do("POST", "/api/v1/workspaces/acme/members", owner, map[string]any{"email": "member@example.com", "role": "member"}))

	p := e.must(201, e.do("POST", "/api/v1/workspaces/acme/projects", member, map[string]any{"key": "WEB", "name": "Web"}))
	pid := str(p.body, "id")
	// Members can't delete projects or manage the workspace.
	e.must(403, e.do("DELETE", "/api/v1/projects/"+pid, member, nil))
	e.must(403, e.do("POST", "/api/v1/workspaces/acme/agents", member, map[string]any{"name": "bot"}))
	e.must(204, e.do("DELETE", "/api/v1/projects/"+pid, owner, nil))
}

func TestTasksBoardAndDAG(t *testing.T) {
	e := newEnv(t)
	tok, ws := e.register("ada@example.com")
	pid := str(e.must(201, e.do("POST", "/api/v1/workspaces/"+ws+"/projects", tok, map[string]any{"key": "API", "name": "API"})).body, "id")

	newTask := func(title string, blockedBy ...string) map[string]any {
		body := map[string]any{"title": title, "flags": []string{"Backend", "backend"}}
		if len(blockedBy) > 0 {
			body["blocked_by"] = blockedBy
		}
		return e.must(201, e.do("POST", "/api/v1/projects/"+pid+"/tasks", tok, body)).body
	}
	design := newTask("design")
	api := newTask("api", design["id"].(string))
	ui := newTask("ui", api["id"].(string))

	if design["key"] != "API-1" || ui["key"] != "API-3" {
		t.Fatalf("task keys: %v %v", design["key"], ui["key"])
	}
	if flags := design["flags"].([]any); len(flags) != 1 || flags[0] != "backend" {
		t.Fatalf("flags not normalised: %v", flags)
	}

	// Closing the loop ui -> design would make a cycle.
	r := e.do("POST", "/api/v1/tasks/"+design["id"].(string)+"/dependencies", tok, map[string]any{"blocker_id": ui["id"]})
	if r.status != 409 || errCode(r) != "dependency_cycle" {
		t.Fatalf("cycle not rejected: %d %s", r.status, r.raw)
	}
	r = e.do("POST", "/api/v1/tasks/"+api["id"].(string)+"/dependencies", tok, map[string]any{"blocker_id": design["id"]})
	if r.status != 409 || errCode(r) != "dependency_exists" {
		t.Fatalf("duplicate edge: %d %s", r.status, r.raw)
	}

	// api is blocked by design, so it can't move yet.
	r = e.do("PATCH", "/api/v1/tasks/"+api["id"].(string), tok, map[string]any{"version": 1, "status": "IN_PROGRESS"})
	if r.status != 409 || errCode(r) != "task_blocked" {
		t.Fatalf("blocked move: %d %s", r.status, r.raw)
	}

	// Finish design; a stale version is refused, the right one works.
	did := design["id"].(string)
	e.must(200, e.do("PATCH", "/api/v1/tasks/"+did, tok, map[string]any{"version": 1, "status": "DONE"}))
	r = e.do("PATCH", "/api/v1/tasks/"+did, tok, map[string]any{"version": 1, "title": "stale edit"})
	if r.status != 409 || errCode(r) != "version_conflict" {
		t.Fatalf("stale version: %d %s", r.status, r.raw)
	}
	e.must(200, e.do("PATCH", "/api/v1/tasks/"+api["id"].(string), tok, map[string]any{"version": 1, "status": "IN_PROGRESS"}))

	board := e.must(200, e.do("GET", "/api/v1/projects/"+pid+"/board", tok, nil))
	cols := board.body["columns"].([]any)
	count := func(i int) int { return len(cols[i].(map[string]any)["tasks"].([]any)) }
	if count(0) != 1 || count(1) != 1 || count(3) != 1 {
		t.Fatalf("board columns wrong: %s", board.raw)
	}

	g := e.must(200, e.do("GET", "/api/v1/projects/"+pid+"/graph", tok, nil))
	nodes := g.body["nodes"].([]any)
	if nodes[0].(map[string]any)["title"] != "design" || nodes[2].(map[string]any)["level"] != float64(2) {
		t.Fatalf("graph order/levels wrong: %s", g.raw)
	}
	ready := g.body["ready"].([]any)
	if len(ready) != 1 || ready[0] != api["id"] {
		t.Fatalf("ready set wrong: %v", ready)
	}

	e.must(204, e.do("DELETE", "/api/v1/tasks/"+api["id"].(string)+"/dependencies/"+did, tok, nil))
	e.must(404, e.do("DELETE", "/api/v1/tasks/"+api["id"].(string)+"/dependencies/"+did, tok, nil))
}

// TestConcurrentCycle fires both halves of a 2-cycle at once; the project
// lock must let exactly one through.
func TestConcurrentCycle(t *testing.T) {
	e := newEnv(t)
	tok, ws := e.register("ada@example.com")
	pid := str(e.must(201, e.do("POST", "/api/v1/workspaces/"+ws+"/projects", tok, map[string]any{"key": "API", "name": "API"})).body, "id")
	a := str(e.must(201, e.do("POST", "/api/v1/projects/"+pid+"/tasks", tok, map[string]any{"title": "a"})).body, "id")
	b := str(e.must(201, e.do("POST", "/api/v1/projects/"+pid+"/tasks", tok, map[string]any{"title": "b"})).body, "id")

	for range 10 {
		var wg sync.WaitGroup
		statuses := make([]int, 2)
		wg.Go(func() {
			statuses[0] = e.do("POST", "/api/v1/tasks/"+a+"/dependencies", tok, map[string]any{"blocker_id": b}).status
		})
		wg.Go(func() {
			statuses[1] = e.do("POST", "/api/v1/tasks/"+b+"/dependencies", tok, map[string]any{"blocker_id": a}).status
		})
		wg.Wait()
		if !(statuses[0] == 201 && statuses[1] == 409 || statuses[0] == 409 && statuses[1] == 201) {
			t.Fatalf("want one 201 and one 409, got %v", statuses)
		}
		// Reset for the next round.
		e.do("DELETE", "/api/v1/tasks/"+a+"/dependencies/"+b, tok, nil)
		e.do("DELETE", "/api/v1/tasks/"+b+"/dependencies/"+a, tok, nil)
	}
}

func TestIdempotency(t *testing.T) {
	e := newEnv(t)
	tok, ws := e.register("ada@example.com")
	pid := str(e.must(201, e.do("POST", "/api/v1/workspaces/"+ws+"/projects", tok, map[string]any{"key": "API", "name": "API"})).body, "id")
	path := "/api/v1/projects/" + pid + "/tasks"

	first := e.must(201, e.do("POST", path, tok, map[string]any{"title": "once"}, "Idempotency-Key: k1"))
	again := e.must(201, e.do("POST", path, tok, map[string]any{"title": "once"}, "Idempotency-Key: k1"))
	if str(first.body, "id") != str(again.body, "id") || again.header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("retry was not replayed: %s vs %s", first.raw, again.raw)
	}
	r := e.do("POST", path, tok, map[string]any{"title": "different"}, "Idempotency-Key: k1")
	if r.status != 422 || errCode(r) != "idempotency_key_reused" {
		t.Fatalf("reused key with new body: %d %s", r.status, r.raw)
	}
	board := e.must(200, e.do("GET", "/api/v1/projects/"+pid+"/board", tok, nil))
	if n := len(board.body["columns"].([]any)[0].(map[string]any)["tasks"].([]any)); n != 1 {
		t.Fatalf("expected exactly 1 task, got %d", n)
	}
}

func TestAgentJobLifecycle(t *testing.T) {
	e := newEnv(t)
	tok, ws := e.register("ada@example.com")
	pid := str(e.must(201, e.do("POST", "/api/v1/workspaces/"+ws+"/projects", tok, map[string]any{"key": "API", "name": "API"})).body, "id")

	ag := e.must(201, e.do("POST", "/api/v1/workspaces/"+ws+"/agents", tok, map[string]any{"name": "coder"}))
	agentKey := str(ag.body, "api_key")
	agentID := str(ag.body, "agent", "id")

	blocker := str(e.must(201, e.do("POST", "/api/v1/projects/"+pid+"/tasks", tok, map[string]any{"title": "schema"})).body, "id")
	task := str(e.must(201, e.do("POST", "/api/v1/projects/"+pid+"/tasks", tok, map[string]any{"title": "endpoint", "blocked_by": []string{blocker}})).body, "id")

	// Can't hand a blocked task to an agent.
	r := e.do("POST", "/api/v1/tasks/"+task+"/agent-jobs", tok, map[string]any{"agent_id": agentID})
	if r.status != 409 || errCode(r) != "task_blocked" {
		t.Fatalf("blocked hand-off: %d %s", r.status, r.raw)
	}
	e.must(200, e.do("PATCH", "/api/v1/tasks/"+blocker, tok, map[string]any{"version": 1, "status": "DONE"}))

	// Nothing to claim yet.
	e.must(204, e.do("POST", "/api/v1/agent/jobs/claim", agentKey, nil))

	job := e.must(201, e.do("POST", "/api/v1/tasks/"+task+"/agent-jobs", tok, map[string]any{"agent_id": agentID, "rules": "write tests first"}))
	jobID := str(job.body, "id")
	r = e.do("POST", "/api/v1/tasks/"+task+"/agent-jobs", tok, map[string]any{"agent_id": agentID})
	if r.status != 409 || errCode(r) != "job_already_open" {
		t.Fatalf("second open job: %d %s", r.status, r.raw)
	}

	// Least privilege: the agent can read but not edit, delete or approve.
	e.must(200, e.do("GET", "/api/v1/tasks/"+task, agentKey, nil))
	e.must(403, e.do("PATCH", "/api/v1/tasks/"+task, agentKey, map[string]any{"version": 1, "title": "hijack"}))
	e.must(403, e.do("DELETE", "/api/v1/tasks/"+task, agentKey, nil))
	e.must(403, e.do("POST", "/api/v1/agent-jobs/"+jobID+"/review", agentKey, map[string]any{"decision": "approve"}))
	// Humans don't use the agent protocol.
	e.must(403, e.do("POST", "/api/v1/agent/jobs/claim", tok, nil))

	claim := e.must(200, e.do("POST", "/api/v1/agent/jobs/claim", agentKey, nil))
	if str(claim.body, "job", "id") != jobID || str(claim.body, "task", "status") != "IN_PROGRESS" || str(claim.body, "job", "rules") != "write tests first" {
		t.Fatalf("claim: %s", claim.raw)
	}
	e.must(200, e.do("POST", "/api/v1/agent/jobs/"+jobID+"/heartbeat", agentKey, nil))

	// Can't review before the agent reports.
	e.must(409, e.do("POST", "/api/v1/agent-jobs/"+jobID+"/review", tok, map[string]any{"decision": "approve"}))

	e.must(200, e.do("POST", "/api/v1/agent/jobs/"+jobID+"/result", agentKey, map[string]any{"outcome": "success", "output": "PR #1"}))
	if s := str(e.must(200, e.do("GET", "/api/v1/tasks/"+task, tok, nil)).body, "status"); s != "IN_REVIEW" {
		t.Fatalf("task status after report = %s", s)
	}

	// Human asks for changes -> back in the queue with the note.
	r = e.do("POST", "/api/v1/agent-jobs/"+jobID+"/review", tok, map[string]any{"decision": "request_changes"})
	if r.status != 422 {
		t.Fatalf("request_changes without note: %d", r.status)
	}
	e.must(200, e.do("POST", "/api/v1/agent-jobs/"+jobID+"/review", tok, map[string]any{"decision": "request_changes", "note": "add tests"}))
	claim = e.must(200, e.do("POST", "/api/v1/agent/jobs/claim", agentKey, nil))
	if str(claim.body, "job", "review_note") != "add tests" {
		t.Fatalf("review note not passed to agent: %s", claim.raw)
	}
	e.must(200, e.do("POST", "/api/v1/agent/jobs/"+jobID+"/result", agentKey, map[string]any{"outcome": "success", "output": "PR #1 with tests"}))
	approved := e.must(200, e.do("POST", "/api/v1/agent-jobs/"+jobID+"/review", tok, map[string]any{"decision": "approve"}))
	if str(approved.body, "status") != "approved" {
		t.Fatalf("approve: %s", approved.raw)
	}
	if s := str(e.must(200, e.do("GET", "/api/v1/tasks/"+task, tok, nil)).body, "status"); s != "DONE" {
		t.Fatalf("task status after approve = %s", s)
	}
}

func TestAgentBackpressureAndRetries(t *testing.T) {
	e := newEnv(t) // QueueLimit 2, MaxRunning 1, MaxAttempts 2
	tok, ws := e.register("ada@example.com")
	pid := str(e.must(201, e.do("POST", "/api/v1/workspaces/"+ws+"/projects", tok, map[string]any{"key": "API", "name": "API"})).body, "id")
	ag := e.must(201, e.do("POST", "/api/v1/workspaces/"+ws+"/agents", tok, map[string]any{"name": "coder"}))
	key, agentID := str(ag.body, "api_key"), str(ag.body, "agent", "id")

	var tasks []string
	for i := range 3 {
		tasks = append(tasks, str(e.must(201, e.do("POST", "/api/v1/projects/"+pid+"/tasks", tok, map[string]any{"title": fmt.Sprint("t", i)})).body, "id"))
	}
	e.must(201, e.do("POST", "/api/v1/tasks/"+tasks[0]+"/agent-jobs", tok, map[string]any{"agent_id": agentID}))
	e.must(201, e.do("POST", "/api/v1/tasks/"+tasks[1]+"/agent-jobs", tok, map[string]any{"agent_id": agentID}))
	r := e.must(429, e.do("POST", "/api/v1/tasks/"+tasks[2]+"/agent-jobs", tok, map[string]any{"agent_id": agentID}))
	if r.header.Get("Retry-After") == "" {
		t.Fatal("429 without Retry-After")
	}

	first := str(e.must(200, e.do("POST", "/api/v1/agent/jobs/claim", key, nil)).body, "job", "id")
	e.must(429, e.do("POST", "/api/v1/agent/jobs/claim", key, nil)) // MaxRunning = 1

	// Failure with attempts left -> requeued; failing again -> failed.
	j := e.must(200, e.do("POST", "/api/v1/agent/jobs/"+first+"/result", key, map[string]any{"outcome": "failure", "output": "tests red"}))
	if str(j.body, "status") != "queued" {
		t.Fatalf("first failure should requeue: %s", j.raw)
	}
	// Oldest queued job is claimed first, which is this one again.
	if id := str(e.must(200, e.do("POST", "/api/v1/agent/jobs/claim", key, nil)).body, "job", "id"); id != first {
		t.Fatalf("claimed %s, want %s (FIFO)", id, first)
	}
	j = e.must(200, e.do("POST", "/api/v1/agent/jobs/"+first+"/result", key, map[string]any{"outcome": "failure", "output": "still red"}))
	if str(j.body, "status") != "failed" {
		t.Fatalf("second failure should fail: %s", j.raw)
	}
	task := e.must(200, e.do("GET", "/api/v1/tasks/"+tasks[0], tok, nil))
	if str(task.body, "status") != "TODO" || task.body["assignee_id"] != nil {
		t.Fatalf("failed job should return task to todo/unassigned: %s", task.raw)
	}

	// Cancel the other job; the agent must not be able to claim it.
	second := e.must(200, e.do("GET", "/api/v1/projects/"+pid+"/agent-jobs?status=queued", tok, nil))
	var list []map[string]any
	_ = json.Unmarshal(second.raw, &list)
	if len(list) != 1 {
		t.Fatalf("queued jobs: %s", second.raw)
	}
	e.must(200, e.do("POST", "/api/v1/agent-jobs/"+list[0]["id"].(string)+"/cancel", tok, nil))
	e.must(204, e.do("POST", "/api/v1/agent/jobs/claim", key, nil))

	// Rotating the key revokes the old one.
	rot := e.must(200, e.do("POST", "/api/v1/workspaces/"+ws+"/agents/"+agentID+"/rotate-key", tok, nil))
	e.must(401, e.do("POST", "/api/v1/agent/jobs/claim", key, nil))
	e.must(204, e.do("POST", "/api/v1/agent/jobs/claim", str(rot.body, "api_key"), nil))
}

// TestLeaseExpiry simulates a crashed agent: its lease runs out, the reaper
// requeues the job, and the agent's late result is refused.
func TestLeaseExpiry(t *testing.T) {
	e := newEnv(t) // MaxAttempts 2
	tok, ws := e.register("ada@example.com")
	pid := str(e.must(201, e.do("POST", "/api/v1/workspaces/"+ws+"/projects", tok, map[string]any{"key": "API", "name": "API"})).body, "id")
	ag := e.must(201, e.do("POST", "/api/v1/workspaces/"+ws+"/agents", tok, map[string]any{"name": "coder"}))
	key, agentID := str(ag.body, "api_key"), str(ag.body, "agent", "id")
	task := str(e.must(201, e.do("POST", "/api/v1/projects/"+pid+"/tasks", tok, map[string]any{"title": "t"})).body, "id")
	jobID := str(e.must(201, e.do("POST", "/api/v1/tasks/"+task+"/agent-jobs", tok, map[string]any{"agent_id": agentID})).body, "id")

	expire := func() {
		t.Helper()
		e.must(200, e.do("POST", "/api/v1/agent/jobs/claim", key, nil))
		if _, err := e.pool.Exec(context.Background(),
			`UPDATE agent_jobs SET lease_expires_at = now() - interval '1 second' WHERE id = $1`, jobID); err != nil {
			t.Fatal(err)
		}
		e.api.MaintainOnce(context.Background())
	}

	expire() // attempt 1 of 2 -> requeued
	if s := str(e.must(200, e.do("GET", "/api/v1/agent-jobs/"+jobID, tok, nil)).body, "status"); s != "queued" {
		t.Fatalf("after first expiry status = %s, want queued", s)
	}
	r := e.do("POST", "/api/v1/agent/jobs/"+jobID+"/heartbeat", key, nil)
	if r.status != 409 || errCode(r) != "lease_lost" {
		t.Fatalf("heartbeat on expired lease: %d %s", r.status, r.raw)
	}

	expire() // attempt 2 of 2 -> failed, task released
	if s := str(e.must(200, e.do("GET", "/api/v1/agent-jobs/"+jobID, tok, nil)).body, "status"); s != "failed" {
		t.Fatalf("after second expiry status = %s, want failed", s)
	}
	if s := str(e.must(200, e.do("GET", "/api/v1/tasks/"+task, tok, nil)).body, "status"); s != "TODO" {
		t.Fatalf("task status = %s, want todo", s)
	}
	r = e.do("POST", "/api/v1/agent/jobs/"+jobID+"/result", key, map[string]any{"outcome": "success", "output": "late"})
	if r.status != 409 {
		t.Fatalf("late result accepted: %d %s", r.status, r.raw)
	}
}

func TestCommentsAndPlanningFields(t *testing.T) {
	e := newEnv(t)
	tok, ws := e.register("ada@example.com")
	pid := str(e.must(201, e.do("POST", "/api/v1/workspaces/"+ws+"/projects", tok, map[string]any{"key": "API", "name": "API"})).body, "id")
	task := e.must(201, e.do("POST", "/api/v1/projects/"+pid+"/tasks", tok, map[string]any{
		"title": "t", "priority": "high", "estimated_hours": 3.5, "due_date": "2027-01-15T00:00:00Z",
	})).body
	if task["priority"] != "HIGH" || task["estimated_hours"] != 3.5 || task["status"] != "TODO" {
		t.Fatalf("create: %v", task)
	}
	tid := task["id"].(string)
	upd := e.must(200, e.do("PATCH", "/api/v1/tasks/"+tid, tok, map[string]any{"version": 1, "actual_hours": 1.25, "due_date": nil})).body
	if upd["actual_hours"] != 1.25 || upd["due_date"] != nil || upd["estimated_hours"] != 3.5 {
		t.Fatalf("patch planning fields: %v", upd)
	}

	ag := e.must(201, e.do("POST", "/api/v1/workspaces/"+ws+"/agents", tok, map[string]any{"name": "coder"}))
	e.must(201, e.do("POST", "/api/v1/tasks/"+tid+"/comments", tok, map[string]any{"content": "please add tests"}))
	e.must(201, e.do("POST", "/api/v1/tasks/"+tid+"/comments", str(ag.body, "api_key"), map[string]any{"content": "on it"}))
	e.must(422, e.do("POST", "/api/v1/tasks/"+tid+"/comments", tok, map[string]any{"content": "  "}))

	r := e.must(200, e.do("GET", "/api/v1/tasks/"+tid+"/comments", tok, nil))
	var list []map[string]any
	_ = json.Unmarshal(r.raw, &list)
	if len(list) != 2 || list[0]["author_kind"] != "human" || list[1]["author_kind"] != "agent" {
		t.Fatalf("comments: %s", r.raw)
	}
}

// TestUpgradeFromOriginalSchema builds the database the way the original
// (Gin) backend left it, fills it with old-style rows, runs the migrations
// and checks the data survived and works through the API.
func TestUpgradeFromOriginalSchema(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping database tests")
	}
	ctx := context.Background()
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	schema := "upgrade_" + hex.EncodeToString(b)
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		pool.Close()
	})

	original, err := os.ReadFile("../db/migrations/0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := auth.HashPassword("password123")
	setup := []string{
		"CREATE SCHEMA " + schema,
		string(original),
		`INSERT INTO users (id, email, password_hash, full_name, role) VALUES
			('11111111-1111-1111-1111-111111111111', 'old@example.com', '` + hash + `', 'Old User', 'dev'),
			('22222222-2222-2222-2222-222222222222', 'pal@example.com', '` + hash + `', 'Pal', 'dev')`,
		`INSERT INTO projects (id, name, key, owner_id) VALUES
			('33333333-3333-3333-3333-333333333333', 'Legacy', 'leg', '11111111-1111-1111-1111-111111111111')`,
		`INSERT INTO project_members (project_id, user_id) VALUES
			('33333333-3333-3333-3333-333333333333', '22222222-2222-2222-2222-222222222222')`,
		`INSERT INTO tasks (id, project_id, task_number, title, status, priority, reporter_id) VALUES
			('44444444-4444-4444-4444-444444444444', '33333333-3333-3333-3333-333333333333', 1, 'first', 'done', 'high', '11111111-1111-1111-1111-111111111111'),
			('55555555-5555-5555-5555-555555555555', '33333333-3333-3333-3333-333333333333', 2, 'second', 'weird', 'MEDIUM', '11111111-1111-1111-1111-111111111111')`,
		`INSERT INTO task_dependencies (project_id, predecessor_id, successor_id) VALUES
			('33333333-3333-3333-3333-333333333333', '44444444-4444-4444-4444-444444444444', '55555555-5555-5555-5555-555555555555')`,
	}
	for _, q := range setup {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("setup %.40q: %v", q, err)
		}
	}

	log := testLogger()
	if err := db.Migrate(ctx, pool, log); err != nil {
		t.Fatal(err)
	}
	// Running again is a no-op.
	if err := db.Migrate(ctx, pool, log); err != nil {
		t.Fatal(err)
	}

	authz, _ := auth.NewAuthorizer()
	api, err := handlers.New(pool, authz, auth.NewTokenIssuer(strings.Repeat("k", 32), time.Hour), log, handlers.QueueSettings{
		LeaseDuration: time.Minute, QueueLimit: 5, MaxRunning: 1, MaxAttempts: 3,
	}, handlers.SessionSettings{RefreshTTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.Routes())
	t.Cleanup(srv.Close)
	e := &testEnv{t: t, srv: srv, api: api, pool: pool}

	// Old users log in with their old passwords.
	tok := str(e.must(200, e.do("POST", "/api/v1/auth/login", "", map[string]any{"email": "old@example.com", "password": "password123"})).body, "token")
	palTok := str(e.must(200, e.do("POST", "/api/v1/auth/login", "", map[string]any{"email": "pal@example.com", "password": "password123"})).body, "token")

	// The project moved into the owner's personal workspace, key uppercased,
	// and the old project member can still see it.
	proj := e.must(200, e.do("GET", "/api/v1/projects/33333333-3333-3333-3333-333333333333", tok, nil)).body
	if proj["key"] != "LEG" {
		t.Fatalf("project: %v", proj)
	}
	e.must(200, e.do("GET", "/api/v1/projects/33333333-3333-3333-3333-333333333333", palTok, nil))

	// Statuses normalised, dependency kept, numbering continues.
	first := e.must(200, e.do("GET", "/api/v1/tasks/44444444-4444-4444-4444-444444444444", tok, nil)).body
	second := e.must(200, e.do("GET", "/api/v1/tasks/55555555-5555-5555-5555-555555555555", tok, nil)).body
	if first["status"] != "DONE" || first["priority"] != "HIGH" || first["key"] != "LEG-1" || second["status"] != "TODO" {
		t.Fatalf("tasks: %v / %v", first, second)
	}
	if bb := second["blocked_by"].([]any); len(bb) != 1 || bb[0] != first["id"] {
		t.Fatalf("dependency lost: %v", second["blocked_by"])
	}
	third := e.must(201, e.do("POST", "/api/v1/projects/33333333-3333-3333-3333-333333333333/tasks", tok, map[string]any{"title": "third"})).body
	if third["key"] != "LEG-3" {
		t.Fatalf("numbering did not continue: %v", third["key"])
	}

	// project_members was folded into workspace_members.
	var exists bool
	err = pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = $1 AND table_name = 'project_members')`, schema).Scan(&exists)
	if err != nil || exists {
		t.Fatalf("project_members should be gone (exists=%v, err=%v)", exists, errors.Unwrap(err))
	}
}
