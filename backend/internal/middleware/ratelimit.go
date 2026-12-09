package middleware

import (
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"devtrack/internal/httpx"
)

// defaultMaxKeys bounds how many keys one Limiter tracks (about 100 bytes
// each), so a flood of distinct addresses can't grow memory without limit.
const defaultMaxKeys = 100_000

// Limiter is a set of token buckets, one per key (a client IP, an email).
// Each bucket holds up to burst tokens and refills continuously at
// burst/per, so "10 per minute" allows 10 at once, then one every 6s.
//
// State is in memory, so limits are per API process. That fits the single
// pod devTrack runs as; several replicas would each allow the full rate.
type Limiter struct {
	mu        sync.Mutex
	burst     float64
	perToken  time.Duration // time to refill one token
	buckets   map[string]*bucket
	maxKeys   int
	lastSweep time.Time
	now       func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time // when tokens was last brought up to date
}

// NewLimiter allows n events per period for each key.
func NewLimiter(n int, per time.Duration) *Limiter {
	return &Limiter{
		burst:    float64(n),
		perToken: per / time.Duration(n),
		buckets:  make(map[string]*bucket),
		maxKeys:  defaultMaxKeys,
		now:      time.Now,
	}
}

// refill brings b up to date at now.
func (l *Limiter) refill(b *bucket, now time.Time) {
	b.tokens = min(l.burst, b.tokens+float64(now.Sub(b.last))/float64(l.perToken))
	b.last = now
}

// Take uses one token from key's bucket. If none is left it reports false
// and how long until one will be.
func (l *Limiter) Take(key string) (ok bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()

	b, found := l.buckets[key]
	if !found {
		if len(l.buckets) >= l.maxKeys || now.Sub(l.lastSweep) >= l.perToken*time.Duration(l.burst) {
			l.sweep(now)
		}
		if len(l.buckets) >= l.maxKeys {
			// Every tracked client is active. Refusing unknown keys would let
			// anyone with enough addresses lock everyone else out, so let
			// this one through untracked; MaxInFlight still caps the load.
			return true, 0
		}
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}

	l.refill(b, now)
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	return false, time.Duration((1 - b.tokens) * float64(l.perToken))
}

// Refund gives back a token taken by Take, for events that turn out not to
// count (a successful login). It never raises a bucket above the burst.
func (l *Limiter) Refund(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b, ok := l.buckets[key]; ok {
		l.refill(b, l.now())
		b.tokens = min(l.burst, b.tokens+1)
	}
}

// sweep forgets buckets that have refilled completely: a full bucket and a
// missing one behave the same.
func (l *Limiter) sweep(now time.Time) {
	for k, b := range l.buckets {
		l.refill(b, now)
		if b.tokens >= l.burst {
			delete(l.buckets, k)
		}
	}
	l.lastSweep = now
}

// size reports how many keys are tracked (for tests).
func (l *Limiter) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}

// RateLimit refuses requests with 429 once key(r) has used up its bucket.
func RateLimit(l *Limiter, key func(*http.Request) string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ok, retry := l.Take(key(r)); !ok {
				WriteRateLimited(w, retry, "too many requests, try again later")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// WriteRateLimited writes a 429 with Retry-After in whole seconds.
func WriteRateLimited(w http.ResponseWriter, retry time.Duration, msg string) {
	w.Header().Set("Retry-After", RetryAfterSeconds(retry))
	httpx.WriteError(w, RateLimited(msg))
}

// RateLimited is the error for a refused request; set Retry-After first.
func RateLimited(msg string) *httpx.Error {
	return &httpx.Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: msg}
}

// RetryAfterSeconds formats d for the Retry-After header, rounding up so
// clients never retry too early.
func RetryAfterSeconds(d time.Duration) string {
	return strconv.Itoa(max(1, int(math.Ceil(d.Seconds()))))
}

// ClientIP returns the address to rate-limit a request by.
//
// In the pod the API is reached only through Caddy (or the Vite dev proxy),
// both on loopback, so the peer address is always 127.0.0.1. For loopback
// peers the last X-Forwarded-For entry is used instead: it is the one the
// proxy itself added, unlike earlier entries, which the client can forge.
// Requests from any other peer use the peer address and ignore the header.
//
// IPv6 clients are grouped by /64, the block one subscriber usually gets,
// so a single client can't dodge the limit by rotating addresses.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	addr = addr.Unmap()

	if addr.IsLoopback() {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			last := xff[strings.LastIndexByte(xff, ',')+1:]
			if fwd, err := netip.ParseAddr(strings.TrimSpace(last)); err == nil {
				addr = fwd.Unmap()
			}
		}
	}

	if addr.Is6() {
		prefix, _ := addr.Prefix(64)
		return prefix.String()
	}
	return addr.String()
}
