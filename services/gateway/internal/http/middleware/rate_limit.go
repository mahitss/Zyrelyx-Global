package middleware

import (
	"math"
	"net"
	"net/http"
	"sync"
	"time"

	"suturehook/gateway/internal/httpx"
)

const maxBuckets = 10000

type bucket struct {
	tokens  float64
	updated time.Time
}

// RateLimiter is a per-IP token bucket. The client address is RemoteAddr.
// X-Forwarded-For is not trusted in this milestone.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	rate    float64
	burst   float64
	now     func() time.Time
}

// NewRateLimiter returns a limiter that allows burst requests and then refills
// at rps tokens per second.
func NewRateLimiter(rps, burst float64) *RateLimiter {
	if rps <= 0 {
		rps = 10
	}
	if burst < 1 {
		burst = 1
	}
	return &RateLimiter{
		buckets: make(map[string]*bucket),
		rate:    rps,
		burst:   burst,
		now:     time.Now,
	}
}

// Middleware returns 429 once the caller has spent its tokens.
func (l *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if probeRequest(r) {
			next.ServeHTTP(w, r)
			return
		}
		if !l.allow(clientIP(r)) {
			w.Header().Set("Retry-After", "1")
			httpx.JSON(w, http.StatusTooManyRequests, map[string]string{
				"error":   "rate_limited",
				"message": "too many requests",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (l *RateLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	entry, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= maxBuckets {
			l.evict(now)
		}
		l.buckets[key] = &bucket{tokens: l.burst - 1, updated: now}
		return true
	}

	elapsed := now.Sub(entry.updated).Seconds()
	if elapsed < 0 {
		elapsed = 0
	}
	entry.tokens = math.Min(l.burst, entry.tokens+elapsed*l.rate)
	entry.updated = now
	if entry.tokens >= 1 {
		entry.tokens--
		return true
	}
	return false
}

func (l *RateLimiter) evict(now time.Time) {
	for key, entry := range l.buckets {
		if now.Sub(entry.updated) > time.Minute {
			delete(l.buckets, key)
		}
	}
	if len(l.buckets) < maxBuckets {
		return
	}
	removed := 0
	for key := range l.buckets {
		delete(l.buckets, key)
		removed++
		if removed >= maxBuckets/2 {
			break
		}
	}
}

func probeRequest(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	return r.URL.Path == "/healthz" || r.URL.Path == "/readyz"
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || host == "" {
		if r.RemoteAddr == "" {
			return "unknown"
		}
		return r.RemoteAddr
	}
	return host
}
