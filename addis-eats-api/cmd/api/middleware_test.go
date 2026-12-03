package main

import (
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
)

// newTestApp: logs go to io.Discard so test output stays clean.
func newTestApp() *application {
	return &application{
		logger: log.New(io.Discard, "", 0),
		config: config{origins: []string{"http://localhost:3000"}},
	}
}

func TestRecoverPanic(t *testing.T) {
	app := newTestApp()

	boom := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/v1/dishes", nil)

	app.recoverPanic(boom).ServeHTTP(rr, req) // no server, no port

	if rr.Code != http.StatusInternalServerError {
		t.Errorf("got %d, want 500", rr.Code)
	}
	if rr.Header().Get("Connection") != "close" {
		t.Error("want Connection: close after a panic")
	}
}

func TestSecureHeaders(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/v1/dishes", nil)

	secureHeaders(next).ServeHTTP(rr, req)

	if got := rr.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := rr.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options = %q, want DENY", got)
	}
}

func TestEnableCORSPreflight(t *testing.T) {
	app := newTestApp()

	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
	})

	req := httptest.NewRequest(http.MethodOptions, "/v1/orders", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Access-Control-Request-Method", "POST")
	rr := httptest.NewRecorder()

	app.enableCORS(next).ServeHTTP(rr, req)

	if rr.Code != http.StatusNoContent {
		t.Errorf("got %d, want 204", rr.Code)
	}
	if got := rr.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Errorf("Allow-Origin = %q, want the echoed origin", got)
	}
	if rr.Header().Get("Access-Control-Allow-Methods") == "" {
		t.Error("want Access-Control-Allow-Methods on a preflight")
	}
	if reached {
		t.Error("a preflight must not reach the next handler")
	}
}

func TestEnableCORSRefusesUnknownOrigin(t *testing.T) {
	app := newTestApp()

	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
	})

	req := httptest.NewRequest("GET", "/v1/dishes", nil)
	req.Header.Set("Origin", "https://evil.example")
	rr := httptest.NewRecorder()

	app.enableCORS(next).ServeHTTP(rr, req)

	if got := rr.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Allow-Origin = %q, want none for a non-whitelisted origin", got)
	}
	if !reached {
		t.Error("a normal request must still reach the next handler (the browser, not the server, enforces CORS)")
	}
}