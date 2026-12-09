// Command api runs the devTrack HTTP API.
//
// Startup: load config -> connect to Postgres (with retries) -> run
// migrations -> compile Cedar policies -> serve. On SIGINT/SIGTERM the
// server stops accepting connections, lets in-flight requests finish (up to
// shutdownTimeout), stops background work, then closes the database pool.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"devtrack/internal/auth"
	"devtrack/internal/config"
	"devtrack/internal/db"
	"devtrack/internal/handlers"
	"devtrack/internal/logx"
	"devtrack/internal/middleware"
	"devtrack/internal/oauth"
)

const (
	shutdownTimeout     = 30 * time.Second
	maintenanceInterval = 30 * time.Second
)

func main() {
	// "api healthcheck" probes the local server and exits 0 or 1. Container
	// health checks use it because the runtime image has no curl or shell.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	log := logx.New(os.Stdout, cfg.IsDevelopment())
	slog.SetDefault(log)

	// Cancelled on SIGINT/SIGTERM; everything long-running watches it.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := connectDB(ctx, cfg.DatabaseURL, log)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool, log); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	authz, err := auth.NewAuthorizer()
	if err != nil {
		return err
	}
	api, err := handlers.New(pool, authz, auth.NewTokenIssuer(cfg.JWTSecret, cfg.JWTTTL), log, handlers.QueueSettings{
		LeaseDuration: cfg.AgentLeaseDuration,
		QueueLimit:    cfg.AgentQueueLimit,
		MaxRunning:    cfg.AgentMaxRunning,
		MaxAttempts:   cfg.AgentMaxAttempts,
	}, handlers.SessionSettings{
		RefreshTTL:   cfg.RefreshTTL,
		CookieSecure: cfg.CookieSecure,
	})
	if err != nil {
		return err
	}
	var providers []*oauth.Provider
	if cfg.GoogleEnabled() {
		providers = append(providers, oauth.Google(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.PublicURL+"/api/v1/auth/oauth/google/callback"))
	}
	if cfg.GitHubEnabled() {
		providers = append(providers, oauth.GitHub(cfg.GitHubClientID, cfg.GitHubClientSecret, cfg.PublicURL+"/api/v1/auth/oauth/github/callback"))
	}
	api.SetOAuthProviders(providers...)
	api.SetAuthRateLimits(
		middleware.NewLimiter(cfg.AuthRateLimit, time.Minute),
		middleware.NewLimiter(cfg.LoginFailureLimit, 15*time.Minute),
	)

	// Outermost first: every request gets an ID, is logged, is protected
	// from panics, then passes the load-shedding limit.
	handler := middleware.Chain(api.Routes(),
		middleware.RequestID,
		middleware.Logging(log),
		middleware.Recover(log),
		middleware.CORS(cfg.AllowedOrigins),
		middleware.MaxInFlight(cfg.MaxInFlight),
	)

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	var wg sync.WaitGroup
	bgCtx, stopBackground := context.WithCancel(context.Background())
	wg.Go(func() { api.RunMaintenance(bgCtx, maintenanceInterval) })

	serveErr := make(chan error, 1)
	go func() {
		log.Info("server listening", "addr", srv.Addr, "env", cfg.Env)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		// Failed to start (e.g. port in use) or died unexpectedly.
		stopBackground()
		wg.Wait()
		return fmt.Errorf("server: %w", err)
	case <-ctx.Done():
		log.Info("shutdown signal received, draining connections")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	shutdownErr := srv.Shutdown(shutdownCtx)

	stopBackground()
	wg.Wait()

	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	if shutdownErr != nil {
		return fmt.Errorf("graceful shutdown: %w", shutdownErr)
	}
	log.Info("server stopped cleanly")
	return nil
}

// connectDB opens the pool and waits for Postgres to accept connections,
// retrying with exponential backoff. In Docker Compose or Kubernetes the
// database often starts after the API, so failing on the first try would
// just cause a crash loop.
func connectDB(ctx context.Context, url string, log *slog.Logger) (*pgxpool.Pool, error) {
	pcfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	pcfg.MaxConns = 20
	pcfg.MaxConnIdleTime = 5 * time.Minute
	pcfg.HealthCheckPeriod = 30 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	backoff := 500 * time.Millisecond
	const attempts = 8
	for i := 1; ; i++ {
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err = pool.Ping(pingCtx)
		cancel()
		if err == nil {
			return pool, nil
		}
		if i == attempts {
			pool.Close()
			return nil, fmt.Errorf("database unreachable after %d attempts: %w", attempts, err)
		}
		log.Warn("database not ready, retrying", "attempt", i, "retry_in", backoff.String(), "err", err)
		select {
		case <-time.After(backoff):
			backoff = min(backoff*2, 8*time.Second)
		case <-ctx.Done():
			pool.Close()
			return nil, ctx.Err()
		}
	}
}

// healthcheck calls GET /health on the local server.
func healthcheck() int {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8000"
	}
	client := http.Client{Timeout: 2 * time.Second}
	res, err := client.Get("http://127.0.0.1:" + port + "/health")
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck: status", res.StatusCode)
		return 1
	}
	return 0
}
