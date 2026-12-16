package middleware

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/theYernar/nuri-backend/internal/domain"
)

type KeyFunc func(r *http.Request) string

type bucket struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

type RateLimiter struct {
	limit   rate.Limit
	burst   int
	ttl     time.Duration
	mu      sync.Mutex
	buckets map[string]*bucket
}

func NewRateLimiter(ctx context.Context, limit rate.Limit, burst int, ttl time.Duration) *RateLimiter {
	rl := &RateLimiter{
		limit:   limit,
		burst:   burst,
		ttl:     ttl,
		buckets: make(map[string]*bucket),
	}
	go rl.cleanupLoop(ctx)
	return rl
}

func (rl *RateLimiter) Allow(key string) bool {
	if key == "" {
		return true
	}
	now := time.Now()
	rl.mu.Lock()
	b, ok := rl.buckets[key]
	if !ok {
		b = &bucket{limiter: rate.NewLimiter(rl.limit, rl.burst)}
		rl.buckets[key] = b
	}
	b.lastSeen = now
	allowed := b.limiter.Allow()
	rl.mu.Unlock()
	return allowed
}

func (rl *RateLimiter) cleanupLoop(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-rl.ttl)
			rl.mu.Lock()
			for k, b := range rl.buckets {
				if b.lastSeen.Before(cutoff) {
					delete(rl.buckets, k)
				}
			}
			rl.mu.Unlock()
		}
	}
}

type LimitRule struct {
	Limiter *RateLimiter
	KeyFunc KeyFunc
}

func RateLimit(rules ...LimitRule) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, rule := range rules {
				key := rule.KeyFunc(r)
				if !rule.Limiter.Allow(key) {
					writeAppError(w, domain.ErrRateLimited)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func ClientIPKey(trustProxy bool) KeyFunc {
	return func(r *http.Request) string {
		if trustProxy {
			if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
				parts := strings.Split(xff, ",")
				if ip := strings.TrimSpace(parts[0]); ip != "" {
					return "ip:" + ip
				}
			}
			if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
				return "ip:" + xri
			}
		}
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			return "ip:" + r.RemoteAddr
		}
		return "ip:" + host
	}
}

func UserIDKey() KeyFunc {
	return func(r *http.Request) string {
		if u, ok := UserFromContext(r.Context()); ok {
			return "user:" + u.ID.String()
		}
		return ""
	}
}

func PerMinute(n int) rate.Limit {
	return rate.Every(time.Minute / time.Duration(n))
}

func PerHour(n int) rate.Limit {
	return rate.Every(time.Hour / time.Duration(n))
}
