package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"https/github.com/Seud-Behru/addis-eats-bacend/internal/auth"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/order"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/user"
)

func newFullTestApp(t *testing.T) (*application, http.Handler) {
	t.Helper()
	users, err := user.NewMemoryStore()
	if err != nil {
		t.Fatal(err)
	}
	tokens := auth.NewRefreshStore()
	app := &application{
		config: config{origins: []string{"http://localhost:3000"}},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		dishes: menu.NewMemoryStore(),
		orders: order.NewMemoryStore(),
		users:  users,
		auth:   auth.NewService(strings.Repeat("k", 32), tokens),
		tokens: tokens,
	}
	return app, app.routes()
}

func tokenFor(t *testing.T, app *application, id string, role user.Role) string {
	t.Helper()
	tok, err := app.auth.NewAccessToken(user.User{ID: id, Role: role})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func doReq(t *testing.T, h http.Handler, method, path, tok, body string) *httptest.ResponseRecorder {
	t.Helper()
	var rBody io.Reader
	if body != "" {
		rBody = bytes.NewBufferString(body)
	}
	req := httptest.NewRequest(method, path, rBody)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestAuthorisationDishesMatrix(t *testing.T) {
	app, h := newFullTestApp(t)
	custTok := tokenFor(t, app, "u-almaz", user.RoleCustomer)
	courTok := tokenFor(t, app, "u-dawit", user.RoleCourier)
	kategnaTok := tokenFor(t, app, "u-kategna", user.RoleRestaurant)
	otherRestTok := tokenFor(t, app, "u-other-rest", user.RoleRestaurant)

	// Public GETs work without a token
	if rr := doReq(t, h, "GET", "/v1/dishes", "", ""); rr.Code != http.StatusOK {
		t.Fatalf("GET /v1/dishes = %d, want 200", rr.Code)
	}

	// POST /v1/dishes: wrong roles -> 403, right role -> 201
	dishBody := `{"name":"Beyaynetu","price_santim":18000,"is_fasting":true}`
	for name, tok := range map[string]string{
		"customer": custTok,
		"courier":  courTok,
	} {
		rr := doReq(t, h, "POST", "/v1/dishes", tok, dishBody)
		if rr.Code != http.StatusForbidden {
			t.Errorf("POST /v1/dishes as %s = %d, want 403", name, rr.Code)
		}
	}

	rr := doReq(t, h, "POST", "/v1/dishes", kategnaTok, dishBody)
	if rr.Code != http.StatusCreated {
		t.Fatalf("POST /v1/dishes as restaurant = %d (%s), want 201", rr.Code, rr.Body.String())
	}
	var created struct {
		Data menu.Dish `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Data.RestaurantID != "u-kategna" {
		t.Errorf("dish RestaurantID = %q, want u-kategna", created.Data.RestaurantID)
	}

	// PATCH /v1/dishes/{id}: wrong role -> 403, wrong restaurant -> 404 (same body as missing), owner -> 200
	patchBody := `{"price_santim":19000}`
	if rr := doReq(t, h, "PATCH", "/v1/dishes/d1", custTok, patchBody); rr.Code != http.StatusForbidden {
		t.Errorf("PATCH /v1/dishes/d1 as customer = %d, want 403", rr.Code)
	}
	if rr := doReq(t, h, "PATCH", "/v1/dishes/d1", courTok, patchBody); rr.Code != http.StatusForbidden {
		t.Errorf("PATCH /v1/dishes/d1 as courier = %d, want 403", rr.Code)
	}

	missingRR := doReq(t, h, "PATCH", "/v1/dishes/d999", kategnaTok, patchBody)
	crossRR := doReq(t, h, "PATCH", "/v1/dishes/d1", otherRestTok, patchBody)
	if missingRR.Code != http.StatusNotFound || crossRR.Code != http.StatusNotFound {
		t.Fatalf("got missing=%d cross=%d, want both 404", missingRR.Code, crossRR.Code)
	}
	if missingRR.Body.String() != crossRR.Body.String() {
		t.Errorf("404 bodies differ: missing=%s cross=%s", missingRR.Body.String(), crossRR.Body.String())
	}

	if rr := doReq(t, h, "PATCH", "/v1/dishes/d1", kategnaTok, patchBody); rr.Code != http.StatusOK {
		t.Errorf("PATCH /v1/dishes/d1 as owner = %d, want 200", rr.Code)
	}
}

func TestAuthorisationOrdersMatrixAndScoping(t *testing.T) {
	app, h := newFullTestApp(t)
	almazTok := tokenFor(t, app, "u-almaz", user.RoleCustomer)
	otherCustTok := tokenFor(t, app, "u-other-cust", user.RoleCustomer)
	kategnaTok := tokenFor(t, app, "u-kategna", user.RoleRestaurant)
	otherRestTok := tokenFor(t, app, "u-other-rest", user.RoleRestaurant)
	dawitTok := tokenFor(t, app, "u-dawit", user.RoleCourier)
	unknownTok := tokenFor(t, app, "u-unknown", user.Role("admin"))

	// POST /v1/orders: non-customers -> 403
	orderBody := `{"area":"Bole","dish_ids":["d1"]}`
	if rr := doReq(t, h, "POST", "/v1/orders", kategnaTok, orderBody); rr.Code != http.StatusForbidden {
		t.Errorf("POST /v1/orders as restaurant = %d, want 403", rr.Code)
	}
	if rr := doReq(t, h, "POST", "/v1/orders", dawitTok, orderBody); rr.Code != http.StatusForbidden {
		t.Errorf("POST /v1/orders as courier = %d, want 403", rr.Code)
	}

	// Place an order as Almaz -> 201
	rr := doReq(t, h, "POST", "/v1/orders", almazTok, orderBody)
	if rr.Code != http.StatusCreated {
		t.Fatalf("POST /v1/orders as almaz = %d (%s), want 201", rr.Code, rr.Body.String())
	}
	var placed struct {
		Data order.Order `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &placed); err != nil {
		t.Fatal(err)
	}
	oid := placed.Data.ID

	// Cross-user GET and PATCH return 404 identical to a missing ID
	missingGet := doReq(t, h, "GET", "/v1/orders/o-0000", otherCustTok, "")
	for name, tok := range map[string]string{
		"other customer":     otherCustTok,
		"other restaurant":   otherRestTok,
		"unassigned courier": dawitTok,
	} {
		crossGet := doReq(t, h, "GET", "/v1/orders/"+oid, tok, "")
		if crossGet.Code != http.StatusNotFound || crossGet.Body.String() != missingGet.Body.String() {
			t.Errorf("GET /v1/orders/%s as %s: code=%d body=%s (want 404 body=%s)", oid, name, crossGet.Code, crossGet.Body.String(), missingGet.Body.String())
		}
		crossPatch := doReq(t, h, "PATCH", "/v1/orders/"+oid, tok, `{"status":"cancelled"}`)
		if crossPatch.Code != http.StatusNotFound || crossPatch.Body.String() != missingGet.Body.String() {
			t.Errorf("PATCH /v1/orders/%s as %s: code=%d body=%s (want 404 body=%s)", oid, name, crossPatch.Code, crossPatch.Body.String(), missingGet.Body.String())
		}
	}

	// Owner can GET
	if rr := doReq(t, h, "GET", "/v1/orders/"+oid, almazTok, ""); rr.Code != http.StatusOK {
		t.Errorf("GET /v1/orders/%s as owner = %d, want 200", oid, rr.Code)
	}
	if rr := doReq(t, h, "GET", "/v1/orders/"+oid, kategnaTok, ""); rr.Code != http.StatusOK {
		t.Errorf("GET /v1/orders/%s as dish restaurant = %d, want 200", oid, rr.Code)
	}

	// GET /v1/orders scoping
	if rr := doReq(t, h, "GET", "/v1/orders", unknownTok, ""); rr.Code != http.StatusForbidden {
		t.Errorf("GET /v1/orders with unknown role = %d, want 403", rr.Code)
	}

	checkListTotal := func(name, path, tok string, wantTotal int) {
		t.Helper()
		res := doReq(t, h, "GET", path, tok, "")
		if res.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200", name, res.Code)
		}
		var list OrderListResponse
		if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		if list.Meta.Total != wantTotal || len(list.Data) != wantTotal {
			t.Errorf("%s: total=%d len=%d, want %d", name, list.Meta.Total, len(list.Data), wantTotal)
		}
	}

	checkListTotal("almaz own", "/v1/orders", almazTok, 1)
	checkListTotal("other customer with ?user_id=u-almaz", "/v1/orders?user_id=u-almaz", otherCustTok, 0)
	checkListTotal("kategna restaurant", "/v1/orders", kategnaTok, 1)
	checkListTotal("dawit courier (none assigned)", "/v1/orders", dawitTok, 0)

	// Customer cannot accept own order (403)
	if rr := doReq(t, h, "PATCH", "/v1/orders/"+oid, almazTok, `{"status":"accepted"}`); rr.Code != http.StatusForbidden {
		t.Errorf("customer setting accepted = %d, want 403", rr.Code)
	}

	// Customer cancels own pending order -> 200; cancel again -> 409
	if rr := doReq(t, h, "PATCH", "/v1/orders/"+oid, almazTok, `{"status":"cancelled"}`); rr.Code != http.StatusOK {
		t.Errorf("customer cancel pending = %d (%s), want 200", rr.Code, rr.Body.String())
	}
	if rr := doReq(t, h, "PATCH", "/v1/orders/"+oid, almazTok, `{"status":"cancelled"}`); rr.Code != http.StatusConflict {
		t.Errorf("customer cancel already cancelled = %d, want 409", rr.Code)
	}

	// Second order: restaurant accepts -> 200, then customer cancel -> 409
	rr2 := doReq(t, h, "POST", "/v1/orders", almazTok, orderBody)
	if rr2.Code != http.StatusCreated {
		t.Fatalf("second order = %d", rr2.Code)
	}
	var placed2 struct {
		Data order.Order `json:"data"`
	}
	_ = json.Unmarshal(rr2.Body.Bytes(), &placed2)
	oid2 := placed2.Data.ID

	if rr := doReq(t, h, "PATCH", "/v1/orders/"+oid2, kategnaTok, `{"status":"accepted"}`); rr.Code != http.StatusOK {
		t.Errorf("restaurant accept = %d, want 200", rr.Code)
	}
	if rr := doReq(t, h, "PATCH", "/v1/orders/"+oid2, almazTok, `{"status":"cancelled"}`); rr.Code != http.StatusConflict {
		t.Errorf("customer cancel after accepted = %d, want 409", rr.Code)
	}
}
