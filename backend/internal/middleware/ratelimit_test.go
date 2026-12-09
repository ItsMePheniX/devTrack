package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeClock is a settable clock for limiter tests.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestLimiter(n int, per time.Duration) (*Limiter, *fakeClock) {
	clock := &fakeClock{t: time.Unix(1_700_000_000, 0)}
	l := NewLimiter(n, per)
	l.now = clock.now
	return l, clock
}

func TestLimiterBurstThenRefill(t *testing.T) {
	l, clock := newTestLimiter(3, time.Minute) // 3 at once, then one every 20s

	for i := range 3 {
		if ok, _ := l.Take("a"); !ok {
			t.Fatalf("take %d refused within burst", i+1)
		}
	}
	ok, retry := l.Take("a")
	if ok {
		t.Fatal("4th take allowed past the burst")
	}
	if retry <= 0 || retry > 20*time.Second {
		t.Fatalf("retry = %s, want (0, 20s]", retry)
	}

	if ok, _ := l.Take("b"); !ok {
		t.Fatal("other key affected by a's bucket")
	}

	clock.advance(20 * time.Second)
	if ok, _ := l.Take("a"); !ok {
		t.Fatal("no token after one refill interval")
	}
	if ok, _ := l.Take("a"); ok {
		t.Fatal("refill gave more than one token")
	}

	clock.advance(time.Hour)
	for i := range 3 {
		if ok, _ := l.Take("a"); !ok {
			t.Fatalf("take %d refused after a long idle period", i+1)
		}
	}
	if ok, _ := l.Take("a"); ok {
		t.Fatal("idle period refilled past the burst")
	}
}

func TestLimiterRefund(t *testing.T) {
	l, _ := newTestLimiter(2, time.Minute)

	l.Take("a")
	l.Refund("a")
	l.Take("a")
	l.Take("a")
	if ok, _ := l.Take("a"); ok {
		t.Fatal("refund was not undone by later takes")
	}

	// Refunding a fresh or full bucket never raises it above the burst.
	l.Refund("b")
	l.Refund("b")
	l.Take("b")
	l.Take("b")
	if ok, _ := l.Take("b"); ok {
		t.Fatal("refund raised the bucket above the burst")
	}
}

func TestLimiterSweepsIdleKeys(t *testing.T) {
	l, clock := newTestLimiter(1, time.Minute)
	l.maxKeys = 2

	l.Take("a")
	l.Take("b")
	clock.advance(time.Minute) // both buckets are full again, so forgettable
	if ok, _ := l.Take("c"); !ok {
		t.Fatal("new key refused although idle keys could be swept")
	}
	if got := l.size(); got != 1 {
		t.Fatalf("size after sweep = %d, want 1", got)
	}
}

func TestLimiterFailsOpenWhenFull(t *testing.T) {
	l, _ := newTestLimiter(1, time.Minute)
	l.maxKeys = 2

	l.Take("a")
	l.Take("b")
	// Both buckets are in use; a third key can't be tracked. Refusing it
	// would let anyone with many addresses lock everyone out, so it passes
	// (MaxInFlight still caps the load).
	for range 3 {
		if ok, _ := l.Take("c"); !ok {
			t.Fatal("untracked key refused while the table is full")
		}
	}
	if ok, _ := l.Take("a"); ok {
		t.Fatal("tracked key lost its state when the table filled up")
	}
}

func TestClientIP(t *testing.T) {
	cases := []struct {
		name, remote, xff, want string
	}{
		{"direct peer", "203.0.113.7:5000", "", "203.0.113.7"},
		{"direct peer ignores spoofed header", "203.0.113.7:5000", "198.51.100.1", "203.0.113.7"},
		{"loopback proxy, last hop wins", "127.0.0.1:41000", "10.9.9.9, 198.51.100.1", "198.51.100.1"},
		{"loopback proxy, no header", "127.0.0.1:41000", "", "127.0.0.1"},
		{"loopback proxy, garbage header", "127.0.0.1:41000", "not-an-ip", "127.0.0.1"},
		{"ipv6 loopback proxy", "[::1]:41000", "198.51.100.1", "198.51.100.1"},
		{"ipv6 grouped by /64", "[2001:db8:1:2:aaaa:bbbb:cccc:dddd]:443", "", "2001:db8:1:2::/64"},
		{"ipv4-mapped ipv6", "[::ffff:203.0.113.7]:443", "", "203.0.113.7"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", nil)
			r.RemoteAddr = c.remote
			if c.xff != "" {
				r.Header.Set("X-Forwarded-For", c.xff)
			}
			if got := ClientIP(r); got != c.want {
				t.Fatalf("ClientIP = %q, want %q", got, c.want)
			}
		})
	}
}

func TestRateLimitMiddleware(t *testing.T) {
	l, _ := newTestLimiter(2, time.Minute)
	h := RateLimit(l, ClientIP)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	send := func(remote string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = remote
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	for range 2 {
		if rec := send("203.0.113.7:1"); rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d within the limit", rec.Code)
		}
	}
	rec := send("203.0.113.7:2")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d past the limit, want 429", rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got != "30" {
		t.Fatalf("Retry-After = %q, want 30", got)
	}
	if body := rec.Body.String(); !strings.Contains(body, `"code":"rate_limited"`) {
		t.Fatalf("body = %s", body)
	}
	if rec := send("198.51.100.1:1"); rec.Code != http.StatusNoContent {
		t.Fatalf("another client was limited: %d", rec.Code)
	}
}
