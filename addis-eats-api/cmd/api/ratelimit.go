package main

import (
	"context"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

type clientBucket struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// ipLimiter manages per-key token buckets and evicts idle entries in the background.
type ipLimiter struct {
	mu      sync.Mutex
	clients map[string]*clientBucket
	rate    rate.Limit
	burst   int
	idleTTL time.Duration
	now     func() time.Time
}

func newIPLimiter(ctx context.Context, r rate.Limit, burst int, idleTTL, sweepInterval time.Duration) *ipLimiter {
	l := &ipLimiter{
		clients: make(map[string]*clientBucket),
		rate:    r,
		burst:   burst,
		idleTTL: idleTTL,
		now:     time.Now,
	}
	if ctx != nil && sweepInterval > 0 {
		go l.sweepLoop(ctx, sweepInterval)
	}
	return l
}

func (l *ipLimiter) sweepLoop(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			l.evictIdle()
		}
	}
}

func (l *ipLimiter) evictIdle() {
	cutoff := l.now().Add(-l.idleTTL)

	l.mu.Lock()
	defer l.mu.Unlock()
	for key, b := range l.clients {
		if b.lastSeen.Before(cutoff) {
			delete(l.clients, key)
		}
	}
}

func (l *ipLimiter) allow(key string) (allowed bool, remaining int, retryAfter int) {
	now := l.now()

	l.mu.Lock()
	b, ok := l.clients[key]
	if !ok {
		b = &clientBucket{limiter: rate.NewLimiter(l.rate, l.burst)}
		l.clients[key] = b
	}
	b.lastSeen = now
	lim := b.limiter
	l.mu.Unlock()

	res := lim.ReserveN(now, 1)
	if !res.OK() {
		return false, 0, 1
	}
	delay := res.DelayFrom(now)
	if delay > 0 {
		res.CancelAt(now)
		sec := int(math.Ceil(delay.Seconds()))
		if sec < 1 {
			sec = 1
		}
		return false, 0, sec
	}

	rem := int(math.Floor(lim.TokensAt(now)))
	if rem < 0 {
		rem = 0
	}
	return true, rem, 0
}

// clientIP extracts the peer IP from RemoteAddr without trusting X-Forwarded-For.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (app *application) rateLimitKey(r *http.Request) string {
	if c := claimsFrom(r); c != nil && c.Subject != "" {
		return "user:" + c.Subject
	}
	if app.auth != nil {
		if raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && raw != "" {
			if c, err := app.auth.Verify(raw); err == nil && c.Subject != "" {
				return "user:" + c.Subject
			}
		}
	}
	return "ip:" + clientIP(r)
}

func (app *application) limitWith(lim *ipLimiter, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if lim == nil {
			next.ServeHTTP(w, r)
			return
		}
		allowed, remaining, retryAfter := lim.allow(app.rateLimitKey(r))
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(lim.burst))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		if !allowed {
			app.rateLimited(w, retryAfter)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (app *application) rateLimit(next http.Handler) http.Handler {
	return app.limitWith(app.globalLimiter, next)
}

func (app *application) rateLimitAuth(next http.Handler) http.Handler {
	return app.limitWith(app.authLimiter, next)
}
