package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"https/github.com/Seud-Behru/addis-eats-bacend/internal/auth"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/user"
)

func TestRequireAuth(t *testing.T) {
	app := newTestApp()
	app.auth = auth.NewService(strings.Repeat("a", 32), auth.NewRefreshStore())
	attacker := auth.NewService(strings.Repeat("b", 32), auth.NewRefreshStore())

	u := user.User{ID: "u-1", Role: user.RoleCustomer}
	good, _ := app.auth.NewAccessToken(u)
	forged, _ := attacker.NewAccessToken(u) // right shape, wrong secret

	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		if c := claimsFrom(r); c == nil || c.Subject != "u-1" {
			t.Errorf("claims missing or wrong inside the handler: %+v", c)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	handler := app.requireAuth(next)

	tests := []struct {
		name        string
		header      string
		wantCode    int
		wantReached bool
	}{
		{"no header", "", 401, false},
		{"not a bearer header", "Basic abc123", 401, false},
		{"rubbish token", "Bearer rubbish", 401, false},
		{"wrong secret", "Bearer " + forged, 401, false},
		{"valid token", "Bearer " + good, 204, true},
	}

	firstBody := ""
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reached = false

			req := httptest.NewRequest("GET", "/v1/orders", nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			if rr.Code != tt.wantCode {
				t.Errorf("got %d, want %d", rr.Code, tt.wantCode)
			}
			if reached != tt.wantReached {
				t.Errorf("handler reached = %v, want %v", reached, tt.wantReached)
			}

			// every 401 must have the identical body
			if tt.wantCode == 401 {
				if firstBody == "" {
					firstBody = rr.Body.String()
				} else if rr.Body.String() != firstBody {
					t.Errorf("401 bodies differ:\n%s\n%s", firstBody, rr.Body.String())
				}
			}
		})
	}
}
