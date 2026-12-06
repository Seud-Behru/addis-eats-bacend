package main

import (
	"encoding/json"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/delivery"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/order"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/validator"
	"errors"
	"net/http"
	"strings"
)

type createOrderRequest struct {
	Area    string   `json:"area"`
	DishIDs []string `json:"dish_ids"`
	Phone   string   `json:"phone"`
}

// normalise rewrites what a person typed into the one form we store.
// It CHANGES values, so it belongs on the request, not in the validator.
func (in *createOrderRequest) normalise() {
	in.Area = strings.TrimSpace(in.Area) // "Bole " -> "Bole"
	in.Phone = normalisePhone(in.Phone)
}

// normalisePhone: strip spaces and hyphens, rewrite a leading +251 as 0.
func normalisePhone(p string) string {
	p = strings.NewReplacer(" ", "", "-", "").Replace(p)
	if strings.HasPrefix(p, "+251") {
		p = "0" + strings.TrimPrefix(p, "+251")
	}
	return p
}

// Validate states every rule for this request. It returns nothing:
// the Validator carries the outcome.
func (in *createOrderRequest) Validate(v *validator.Validator) {
	v.Check(in.Phone != "", "phone", "must be provided")
	v.Check(validator.Matches(in.Phone, validator.PhoneRx),
		"phone", "must be a valid TeleBirr number")

	v.Check(in.Area != "", "area", "must be provided")
	v.Check(validator.In(in.Area, delivery.ServedAreas...),
		"area", "must be a served delivery area")

	v.Check(len(in.DishIDs) > 0, "dish_ids", "must not be empty")
	v.Check(len(in.DishIDs) <= 50, "dish_ids", "must not contain more than 50 items")
	v.Check(validator.Unique(in.DishIDs), "dish_ids", "must not contain duplicates")
}

type updateOrderRequest struct {
	Status *string `json:"status"`
}

func (in *updateOrderRequest) Validate(v *validator.Validator) {
	v.Check(in.Status != nil, "status", "must be provided")
	if in.Status != nil { // guard: do not dereference what the check above just rejected
		_, err := order.ParseStatus(*in.Status)
		v.Check(err == nil, "status", "must be one of placed, accepted, cooking, on_the_way, delivered")
	}
}

// createOrder: POST /v1/orders
func (app *application) createOrder(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1_048_576)

	// 1. PARSE — can I read this at all?  (400)
	var in createOrderRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		app.badRequest(w, "malformed JSON body")
		return
	}

	// 2. VALIDATE — are the values usable?  (422)
	in.normalise()
	v := validator.New()
	in.Validate(v)
	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}

	// 3. ACT — does the store / domain permit it?  (422, 409, 201)
	items := make([]menu.Dish, 0, len(in.DishIDs))
	for _, id := range in.DishIDs {
		d, err := app.dishes.ByID(id)
		if err != nil {
			if errors.Is(err, menu.ErrNotFound) {
				// "does this dish exist" is a store fact, so it stays here
				err = &validator.Error{Fields: map[string]string{
					"dish_ids": "dish " + id + " does not exist",
				}}
			}
			app.handleError(w, r, err)
			return
		}
		items = append(items, d) // price from the STORE
	}

	o := order.New(in.Area, in.Phone, items)
	if _, err := o.ComputeTotal(); err != nil {
		app.handleError(w, r, err)
		return
	}
	if err := app.orders.Create(&o); err != nil {
		app.handleError(w, r, err)
		return
	}

	w.Header().Set("Location", "/v1/orders/"+o.ID)
	writeJSON(w, http.StatusCreated, envelope{"data": o})
}

// @Summary      Fetch one order
// @Description  Never cached (Cache-Control: no-store).
// @Tags         orders
// @Produce      json
// @Param        id   path      string  true  "Order ID"  example(o-1a2b)
// @Success      200  {object}  OrderResponse
// @Failure      404  {object}  ErrorResponse  "No such order, or malformed id"
// @Failure      500  {object}  ErrorResponse
// @Router       /v1/orders/{id} [get]
func (app *application) showOrder(w http.ResponseWriter, r *http.Request) {
	id, err := readID(r)
	if err != nil {
		app.notFound(w, "order not found")
		return
	}

	o, err := app.orders.ByID(id)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, envelope{"data": o})
}
// @Summary      Advance an order's status
// @Description  Only "status" is accepted. An order may only move one step forward.
// @Tags         orders
// @Accept       json
// @Produce      json
// @Param        id      path      string              true  "Order ID"
// @Param        status  body      updateOrderRequest  true  "New status"
// @Success      200     {object}  OrderResponse
// @Failure      400     {object}  ErrorResponse  "Malformed JSON or unknown field"
// @Failure      404     {object}  ErrorResponse  "No such order"
// @Failure      409     {object}  ErrorResponse  "Transition not allowed"
// @Failure      422     {object}  ErrorResponse  "status missing or not a valid status"
// @Failure      500     {object}  ErrorResponse
// @Router       /v1/orders/{id} [patch]
func (app *application) updateOrder(w http.ResponseWriter, r *http.Request) {
	id, err := readID(r)
	if err != nil {
		app.notFound(w, "order not found")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1_048_576)
	var in updateOrderRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		app.badRequest(w, "malformed JSON body")
		return
	}

	v := validator.New()
	in.Validate(v)
	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}

	next, err := order.ParseStatus(*in.Status) // safe: Validate already accepted it
	if err != nil {
		app.handleError(w,r, err)
		return
	}

	o, err := app.orders.UpdateStatus(id, next)
	if err != nil {
		app.handleError(w, r, err) // 404 or 409 or 500, decided in ONE place
		return
	}

	writeJSON(w, http.StatusOK, envelope{"data": o})
}