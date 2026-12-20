package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"https/github.com/Seud-Behru/addis-eats-bacend/internal/order"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/user"
)

func TestIPLimiterRefillAndIdleEviction(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	lim := newIPLimiter(nil, rate.Limit(1), 2, time.Minute, 0)
	lim.now = func() time.Time { return now }

	if ok, _, _ := lim.allow("ip:1.2.3.4"); !ok {
		t.Fatal("1st request must be allowed")
	}
	if ok, _, _ := lim.allow("ip:1.2.3.4"); !ok {
		t.Fatal("2nd request must be allowed (burst 2)")
	}
	if ok, rem, retry := lim.allow("ip:1.2.3.4"); ok || rem != 0 || retry < 1 {
		t.Fatalf("3rd request must be rejected: ok=%v rem=%d retry=%d", ok, rem, retry)
	}

	// Advance clock by 1s -> 1 token refilled
	now = now.Add(time.Second)
	if ok, _, _ := lim.allow("ip:1.2.3.4"); !ok {
		t.Fatal("request after 1s refill must be allowed")
	}

	// Advance past idleTTL -> idle client evicted
	now = now.Add(2 * time.Minute)
	lim.evictIdle()
	if len(lim.clients) != 0 {
		t.Fatalf("expected 0 clients after eviction, got %d", len(lim.clients))
	}
}

func TestClientIPIgnoresXForwardedFor(t *testing.T) {
	req := httptest.NewRequest("GET", "/v1/dishes", nil)
	req.RemoteAddr = "198.51.100.7:54321"
	req.Header.Set("X-Forwarded-For", "127.0.0.1")

	if got := clientIP(req); got != "198.51.100.7" {
		t.Fatalf("clientIP = %q, want 198.51.100.7", got)
	}
}

func TestLoginRateLimit429AndRetryAfter(t *testing.T) {
	app, _ := newFullTestApp(t)
	app.authLimiter = newIPLimiter(nil, rate.Every(12*time.Second), 5, time.Minute, 0)
	h := app.routes()

	body := `{"phone":"0911223344","password":"wrong-password"}`
	for i := 1; i <= 5; i++ {
		rr := doReq(t, h, "POST", "/v1/auth/login", "", body)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: got %d, want 401", i, rr.Code)
		}
	}

	rr := doReq(t, h, "POST", "/v1/auth/login", "", body)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("6th attempt: got %d, want 429", rr.Code)
	}
	if rr.Header().Get("Retry-After") == "" {
		t.Error("expected Retry-After header on 429")
	}
	if rr.Header().Get("X-RateLimit-Limit") != "5" {
		t.Errorf("X-RateLimit-Limit = %q, want 5", rr.Header().Get("X-RateLimit-Limit"))
	}
	if rr.Header().Get("X-RateLimit-Remaining") != "0" {
		t.Errorf("X-RateLimit-Remaining = %q, want 0", rr.Header().Get("X-RateLimit-Remaining"))
	}
}

func TestMassAssignmentRejected(t *testing.T) {
	app, h := newFullTestApp(t)
	almazTok := tokenFor(t, app, "u-almaz", user.RoleCustomer)
	kategnaTok := tokenFor(t, app, "u-kategna", user.RoleRestaurant)

	// Place an order and capture its server-computed total
	rr := doReq(t, h, "POST", "/v1/orders", almazTok, `{"area":"Bole","dish_ids":["d1"]}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create order = %d", rr.Code)
	}
	var created struct {
		Data order.Order `json:"data"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &created)

	// Attempt mass assignment of total_santim on PATCH /v1/orders/{id}
	badOrder := doReq(t, h, "PATCH", "/v1/orders/"+created.Data.ID, almazTok, `{"status":"cancelled","total_santim":1}`)
	if badOrder.Code != http.StatusBadRequest {
		t.Fatalf("PATCH order with total_santim = %d, want 400", badOrder.Code)
	}
	got, _ := app.orders.ByID(created.Data.ID)
	if got.TotalSantim != created.Data.TotalSantim {
		t.Fatalf("TotalSantim mutated to %d, want %d", got.TotalSantim, created.Data.TotalSantim)
	}

	// Attempt mass assignment of restaurant_id on PATCH /v1/dishes/{id}
	badDish := doReq(t, h, "PATCH", "/v1/dishes/d1", kategnaTok, `{"price_santim":12000,"restaurant_id":"u-attacker"}`)
	if badDish.Code != http.StatusBadRequest {
		t.Fatalf("PATCH dish with restaurant_id = %d, want 400", badDish.Code)
	}
}

func TestCORSExactMatchOrigin(t *testing.T) {
	app := newTestApp()

	for _, tc := range []struct {
		origin string
		want   string
	}{
		{"http://localhost:3000", "http://localhost:3000"},
		{"http://localhost:3000.evil.com", ""},
		{"https://evil.localhost:3000", ""},
	} {
		req := httptest.NewRequest("GET", "/v1/dishes", nil)
		req.Header.Set("Origin", tc.origin)
		rr := httptest.NewRecorder()
		app.enableCORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rr, req)
		if got := rr.Header().Get("Access-Control-Allow-Origin"); got != tc.want {
			t.Errorf("origin %q: Allow-Origin = %q, want %q", tc.origin, got, tc.want)
		}
	}
}
