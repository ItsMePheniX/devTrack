package config

import (
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

const minSecretLen = 32

type Config struct {
	Port        int
	Env         string
	DatabaseURL string
	JWTSecret   string

	// JWTTTL is how long a human access token (JWT) stays valid. Keep it
	// short: clients get a new one from /auth/refresh.
	JWTTTL time.Duration
	// RefreshTTL is how long a login session lasts before the user must log
	// in again (absolute, not extended by use).
	RefreshTTL time.Duration
	// CookieSecure sets the Secure flag on the refresh-token cookie. On by
	// default; COOKIE_SECURE=false is only needed for plain-HTTP setups on
	// hosts other than localhost.
	CookieSecure bool
	// AllowedOrigins lists browser origins allowed by CORS (comma-separated
	// in ALLOWED_ORIGINS). Empty means no cross-origin access.
	AllowedOrigins []string
	// MaxInFlight caps concurrent requests; extra requests get 503 instead
	// of piling up (backpressure).
	MaxInFlight int

	// AuthRateLimit is how many requests one client IP may send to the
	// sign-in endpoints (register, login, refresh, OAuth) per minute.
	AuthRateLimit int
	// LoginFailureLimit is how many failed logins one account (email) may
	// have per 15 minutes, from any IP, before login is refused for it.
	LoginFailureLimit int

	// Agent job queue limits.
	AgentLeaseDuration time.Duration // how long a claimed job stays reserved without a heartbeat
	AgentQueueLimit    int           // max queued jobs per agent before new hand-offs are refused
	AgentMaxRunning    int           // max jobs one agent may run at the same time
	AgentMaxAttempts   int           // retries before a job is marked failed

	// Sign-in providers. A provider is on only when both its client ID and
	// secret are set. PublicURL is the address users open devTrack at (for
	// example http://localhost:8080); OAuth callback URLs are built from it
	// and must match what is registered with each provider.
	PublicURL          string
	GoogleClientID     string
	GoogleClientSecret string
	GitHubClientID     string
	GitHubClientSecret string
}

// GoogleEnabled reports whether Google sign-in is configured.
func (c *Config) GoogleEnabled() bool { return c.GoogleClientID != "" }

// GitHubEnabled reports whether GitHub sign-in is configured.
func (c *Config) GitHubEnabled() bool { return c.GitHubClientID != "" }

func Load() (*Config, error) {
	var errs []error

	if err := godotenv.Load(); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Normal in Docker/production: config comes from the environment.
			log.Println("config: no .env file, using environment variables only")
		} else {
			// The file exists but couldn't be parsed. That's a real problem.
			errs = append(errs, fmt.Errorf("read .env: %w", err))
		}
	}

	dbURL, err := requireEnv("DATABASE_URL")
	if err != nil {
		errs = append(errs, err)
	}

	secret, err := requireEnv("JWT_SECRET")
	if err != nil {
		errs = append(errs, err)
	} else if len(secret) < minSecretLen {
		// Report the length, never the secret itself.
		errs = append(errs, fmt.Errorf("JWT_SECRET must be at least %d bytes (got %d)", minSecretLen, len(secret)))
	}

	port, err := strconv.Atoi(getEnv("PORT", "8000"))
	if err != nil {
		errs = append(errs, fmt.Errorf("PORT must be a number: %w", err))
	} else if port < 1 || port > 65535 {
		errs = append(errs, fmt.Errorf("PORT must be between 1 and 65535 (got %d)", port))
	}

	// Default to the stricter mode: forgetting ENV on a server must never
	// switch on development-only behaviour.
	env := getEnv("ENV", "production")
	if env != "development" && env != "production" {
		errs = append(errs, fmt.Errorf("ENV must be \"development\" or \"production\" (got %q)", env))
	}

	jwtTTL := durationEnv("JWT_TTL", 15*time.Minute, &errs)
	refreshTTL := durationEnv("REFRESH_TTL", 30*24*time.Hour, &errs)
	if refreshTTL <= jwtTTL {
		errs = append(errs, fmt.Errorf("REFRESH_TTL (%s) must be longer than JWT_TTL (%s)", refreshTTL, jwtTTL))
	}
	cookieSecure := true
	if raw := os.Getenv("COOKIE_SECURE"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("COOKIE_SECURE must be true or false (got %q)", raw))
		}
		cookieSecure = v || err != nil
	}
	maxInFlight := intEnv("MAX_IN_FLIGHT", 256, 1, 100_000, &errs)
	authRateLimit := intEnv("AUTH_RATE_LIMIT", 20, 1, 100_000, &errs)
	loginFailureLimit := intEnv("LOGIN_FAILURE_LIMIT", 10, 1, 10_000, &errs)
	lease := durationEnv("AGENT_LEASE", 5*time.Minute, &errs)
	queueLimit := intEnv("AGENT_QUEUE_LIMIT", 20, 1, 10_000, &errs)
	maxRunning := intEnv("AGENT_MAX_RUNNING", 2, 1, 100, &errs)
	maxAttempts := intEnv("AGENT_MAX_ATTEMPTS", 3, 1, 10, &errs)

	var origins []string
	for _, o := range strings.Split(os.Getenv("ALLOWED_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins = append(origins, o)
		}
	}

	googleID, googleSecret := oauthPair("GOOGLE", &errs)
	githubID, githubSecret := oauthPair("GITHUB", &errs)
	publicURL := strings.TrimRight(os.Getenv("PUBLIC_URL"), "/")
	if googleID != "" || githubID != "" {
		u, err := url.Parse(publicURL)
		switch {
		case publicURL == "":
			errs = append(errs, errors.New("PUBLIC_URL is required when Google or GitHub sign-in is configured"))
		case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" || u.RawQuery != "":
			errs = append(errs, fmt.Errorf("PUBLIC_URL must be an origin like https://devtrack.example.com (got %q)", publicURL))
		}
	}

	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	return &Config{
		Port:               port,
		Env:                env,
		DatabaseURL:        dbURL,
		JWTSecret:          secret,
		JWTTTL:             jwtTTL,
		RefreshTTL:         refreshTTL,
		CookieSecure:       cookieSecure,
		AllowedOrigins:     origins,
		MaxInFlight:        maxInFlight,
		AuthRateLimit:      authRateLimit,
		LoginFailureLimit:  loginFailureLimit,
		AgentLeaseDuration: lease,
		AgentQueueLimit:    queueLimit,
		AgentMaxRunning:    maxRunning,
		AgentMaxAttempts:   maxAttempts,
		PublicURL:          publicURL,
		GoogleClientID:     googleID,
		GoogleClientSecret: googleSecret,
		GitHubClientID:     githubID,
		GitHubClientSecret: githubSecret,
	}, nil
}

// IsDevelopment reports whether development-only behaviour may be enabled.
func (c *Config) IsDevelopment() bool { return c.Env == "development" }

// intEnv parses an optional integer in [min, max], recording any error.
func intEnv(key string, fallback, min, max int, errs *[]error) int {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s must be a number: %w", key, err))
		return fallback
	}
	if v < min || v > max {
		*errs = append(*errs, fmt.Errorf("%s must be between %d and %d (got %d)", key, min, max, v))
	}
	return v
}

// durationEnv parses an optional positive Go duration such as "30s" or "24h".
func durationEnv(key string, fallback time.Duration, errs *[]error) time.Duration {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		*errs = append(*errs, fmt.Errorf("%s must be a positive duration like 30s or 24h (got %q)", key, raw))
		return fallback
	}
	return d
}

// getEnv returns the value of key, or fallback if it is unset or empty.
func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// requireEnv returns the value of key, or an error if it is unset or empty.
func requireEnv(key string) (string, error) {
	v := os.Getenv(key)
	if v == "" {
		return "", fmt.Errorf("%s is required", key)
	}
	return v, nil
}

// oauthPair reads PREFIX_CLIENT_ID and PREFIX_CLIENT_SECRET. Both or
// neither must be set; one without the other is a configuration mistake.
func oauthPair(prefix string, errs *[]error) (id, secret string) {
	id = strings.TrimSpace(os.Getenv(prefix + "_CLIENT_ID"))
	secret = strings.TrimSpace(os.Getenv(prefix + "_CLIENT_SECRET"))
	if (id == "") != (secret == "") {
		*errs = append(*errs, fmt.Errorf("%s_CLIENT_ID and %s_CLIENT_SECRET must be set together", prefix, prefix))
		return "", ""
	}
	return id, secret
}
