package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// ---------- plumbing ----------

// An unexported custom type means no other package can ever build a key
// that collides with ours.
type contextKey string

const requestIDKey contextKey = "requestID"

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
				w.Header().Set("Connection", "close") // this connection's state is no longer trustworthy
				app.serverError(w, fmt.Errorf("panic: %v", rec))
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

		ctx := context.WithValue(r.Context(), requestIDKey, id)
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
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code) // pass it on, or the response breaks
}

func (app *application) logRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		// default 200: a handler that only calls Write never calls WriteHeader
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(sw, r) // pass sw, NOT w, or it always logs 200

		// AFTER next: only now do we know the status and duration.
		// Never log the body, a phone number, or the query string.
		app.logger.Printf("%s %s %d %s %s",
			r.Method, r.URL.Path, sw.status,
			time.Since(start).Round(time.Millisecond),
			requestIDFrom(r))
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