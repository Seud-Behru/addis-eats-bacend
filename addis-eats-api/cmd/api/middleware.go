package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/auth"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/user"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
)

// ---------- plumbing ----------

// An unexported custom type means no other package can ever build a key
// that collides with ours.
type contextKey string

const (
	requestIDKey contextKey = "requestID"
	loggerKey    contextKey = "logger"
	userKey      contextKey = "claims"      // NEW: the verified token claims
	metaKey      contextKey = "requestMeta" // NEW: lets inner middleware talk to logRequest
)

// requestMeta is shared BY POINTER. logRequest is OUTSIDE requireAuth, so it
// cannot see the claims requireAuth puts in a new request. Instead logRequest
// plants this struct, requireAuth fills it in, and logRequest reads it after
// the handler returns.
type requestMeta struct {
	userID string
	role   user.Role
}

// loggerFrom returns the request-scoped logger. It NEVER returns nil:
// a logging bug must not be the thing that takes the server down.
func loggerFrom(r *http.Request) *slog.Logger {
	if l, ok := r.Context().Value(loggerKey).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}

// middleware is the whole pattern: take a handler, return a handler.
type middleware func(http.Handler) http.Handler

// chain applies middleware so the list reads in EXECUTION order:
// first in the list = outermost = runs first on the way in.
func chain(h http.Handler, m ...middleware) http.Handler {
	for i := len(m) - 1; i >= 0; i-- { // apply in reverse
		h = m[i](h)
	}
	return h
}

// requestIDFrom reads the id back out of the context (comma-ok, never panics).
func requestIDFrom(r *http.Request) string {
	id, ok := r.Context().Value(requestIDKey).(string)
	if !ok {
		return "unknown"
	}
	return id
}

// ---------- 1. recoverPanic: keeps the server alive ----------

func (app *application) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		defer func() {
			if rec := recover(); rec != nil {
				w.Header().Set("Connection", "close")

				// recoverPanic sits OUTSIDE requestID, so r has no logger yet.
				// requestID already put the id on the response header: rebuild a logger from it.
				if id := w.Header().Get("X-Request-Id"); id != "" {
					ctx := context.WithValue(r.Context(), loggerKey, app.logger.With("request_id", id))
					r = r.WithContext(ctx)
				}

				app.serverError(w, r, fmt.Errorf("panic: %v", rec)) // r is new here
			}
		}()

		next.ServeHTTP(w, r)
	})
}

// ---------- 2. requestID ----------

func (app *application) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Accept an incoming id (client or proxy), but it is untrusted input
		// that ends up in logs: cap it and strip everything odd.
		id := cleanRequestID(r.Header.Get("X-Request-Id"))
		if id == "" {
			id = newRequestID()
		}

		w.Header().Set("X-Request-Id", id)

		// With returns a NEW logger; every line it writes carries request_id.
		reqLogger := app.logger.With("request_id", id)

		ctx := context.WithValue(r.Context(), requestIDKey, id)
		ctx = context.WithValue(ctx, loggerKey, reqLogger)
		next.ServeHTTP(w, r.WithContext(ctx)) // r.WithContext returns a NEW request: pass it on
	})
}

func newRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// cleanRequestID keeps at most 64 characters, letters/digits/hyphen only.
func cleanRequestID(raw string) string {
	if len(raw) > 64 {
		raw = raw[:64]
	}
	var b strings.Builder
	for _, c := range raw {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// ---------- 3. logRequest + statusWriter ----------

// http.ResponseWriter does not expose the status that was written,
// so wrap it and remember. Embedding promotes Header() and Write() for free.
type statusWriter struct {
	http.ResponseWriter // embedded interface
	status              int
	written             int // bytes sent in the body
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	n, err := w.ResponseWriter.Write(b)
	w.written += n
	return n, err
}

func (app *application) logRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}

		meta := &requestMeta{}
		r = r.WithContext(context.WithValue(r.Context(), metaKey, meta))

		next.ServeHTTP(sw, r)

		level := slog.LevelInfo
		if r.URL.Path == "/health" {
			level = slog.LevelDebug
		}

		attrs := []any{
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"bytes", sw.written,
		}
		if meta.userID != "" { // only authenticated requests have one
			attrs = append(attrs, "user_id", meta.userID, "role", meta.role)
		}

		loggerFrom(r).Log(r.Context(), level, "request completed", attrs...)
	})
}

// ---------- 4. secureHeaders ----------

// A plain function (no app needed). Headers MUST be set before next runs,
// because after next the response has already been sent.
func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		// Strict-Transport-Security is deliberately absent: only set it once TLS is live.
		next.ServeHTTP(w, r)
	})
}

// ---------- 5. enableCORS (origin whitelist, never a wildcard) ----------

func (app *application) enableCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin") // or a cache serves one origin's answer to another

		origin := r.Header.Get("Origin")
		if origin != "" && slices.Contains(app.config.origins, origin) {
			// echo the ONE matching origin, not a list and not "*"
			w.Header().Set("Access-Control-Allow-Origin", origin)

			// a preflight: OPTIONS + Access-Control-Request-Method
			if r.Method == http.MethodOptions &&
				r.Header.Get("Access-Control-Request-Method") != "" {

				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
				w.Header().Set("Access-Control-Max-Age", "3600") // browser may cache the answer for an hour
				w.WriteHeader(http.StatusNoContent)
				return // short-circuit: the handler never sees an OPTIONS
			}
		}

		next.ServeHTTP(w, r)
	})
}

// ---------- requireAuth: fills the slot Day 59 left open ----------

// requireAuth is the first middleware that REFUSES a request (the third kind:
// short-circuit). Applied per route, never globally, so GET /v1/dishes stays public.
func (app *application) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// a cache must never serve one user's response to another
		w.Header().Add("Vary", "Authorization")

		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || raw == "" {
			app.invalidToken(w)
			return // next NEVER runs
		}

		claims, err := app.auth.Verify(raw)
		if err != nil {
			app.invalidToken(w) // same 401, same body, whatever went wrong
			return
		}

		// tell the outer logRequest who this was (it prints after we return)
		if meta, ok := r.Context().Value(metaKey).(*requestMeta); ok {
			meta.userID = claims.Subject
			meta.role = claims.Role
		}

		// downstream: the verified identity, and a logger that carries user_id and role
		ctx := context.WithValue(r.Context(), userKey, claims)
		ctx = context.WithValue(ctx, loggerKey, loggerFrom(r).With("user_id", claims.Subject, "role", claims.Role))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// requireRole is a middleware factory that restricts a route to the given roles.
// Must run inside requireAuth; fails closed with 403 if claims are missing.
func (app *application) requireRole(roles ...user.Role) middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims := claimsFrom(r)
			if claims == nil || !slices.Contains(roles, claims.Role) {
				app.forbidden(w, "you do not have permission to access this resource")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// claimsFrom returns the verified claims, or nil when the route has no
// requireAuth (a wiring bug the caller must fail closed on).
func claimsFrom(r *http.Request) *auth.Claims {
	claims, _ := r.Context().Value(userKey).(*auth.Claims)
	return claims
}
