package main

import (
	"encoding/json"
	"errors"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/delivery"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/order"
	"net/http"
)

type createOrderRequest struct {
	Area    string   `json:"area"`
	DishIDs []string `json:"dish_ids"`
	Phone   string   `json:"phone"`
}

// updateOrderRequest accepts ONLY a status. It is a pointer so we can tell
// "status missing" (nil) from "status present" — see slide 13.
type updateOrderRequest struct {
	Status *string `json:"status"`
}

// createOrder: POST /v1/orders
func (app *application) createOrder(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1_048_576)

	var in createOrderRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(&in); err != nil {
		app.badRequest(w, "malformed JSON body")
		return
	}

	items := make([]menu.Dish, 0, len(in.DishIDs))
	for _, id := range in.DishIDs {
		d, err := app.dishes.ByID(id)
		if err != nil { // unknown id, or store failure
			app.badRequest(w, "unknown dish "+id)
			return
		}
		items = append(items, d) // price comes from the STORE, never the client
	}

	o := order.New(in.Area, in.Phone, items)
	if _, err := o.ComputeTotal(); err != nil { // domain rules, not handler rules
		switch {
		case errors.Is(err, delivery.ErrUnservedArea):
			app.badRequest(w, "we do not deliver to "+in.Area)
		case errors.Is(err, order.ErrEmptyOrder):
			app.badRequest(w, "dish_ids must not be empty")
		default:
			app.serverError(w, err)
		}
		return
	}

	if err := app.orders.Create(&o); err != nil { // sets o.ID and o.PlacedAt
		app.serverError(w, err)
		return
	}

	w.Header().Set("Location", "/v1/orders/"+o.ID) // 201 must say where it lives
	writeJSON(w, http.StatusCreated, envelope{"data": o})
}

// showOrder: GET /v1/orders/{id}
func (app *application) showOrder(w http.ResponseWriter, r *http.Request) {
	// 1. PARSE
	id, err := readID(r)
	if err != nil {
		app.notFound(w, "order not found")
		return
	}

	// 2. DELEGATE
	o, err := app.orders.ByID(id)
	switch {
	case errors.Is(err, order.ErrNotFound):
		app.notFound(w, "order not found")
	case err != nil:
		app.serverError(w, err)
	default:
		// 3. RESPOND — an order is private and volatile: never cache it
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, envelope{"data": o})
	}
}

// updateOrder: PATCH /v1/orders/{id}   body: {"status":"cooking"}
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
	if in.Status == nil {
		app.badRequest(w, "status must be provided")
		return
	}

	next, err := order.ParseStatus(*in.Status)
	if err != nil {
		app.badRequest(w, "status is not a valid order status")
		return
	}

	o, err := app.orders.UpdateStatus(id, next)
	switch {
	case errors.Is(err, order.ErrNotFound):
		app.notFound(w, "order not found")
	case errors.Is(err, order.ErrIllegalTransition):
		app.conflict(w, "that transition is not allowed") // 409, not 400
	case err != nil:
		app.serverError(w, err)
	default:
		writeJSON(w, http.StatusOK, envelope{"data": o})
	}
}