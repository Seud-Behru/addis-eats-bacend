package main

import (
	"errors"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/delivery"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/order"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/user"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/validator"
	"net/http"
	"strings"
)

// No phone and no user id here: who is ordering comes from the signed token,
// never from the body. A client can no longer order as somebody else.
type createOrderRequest struct {
	Area    string   `json:"area"`
	DishIDs []string `json:"dish_ids"`
}

func (in *createOrderRequest) normalise() {
	in.Area = strings.TrimSpace(in.Area) // "Bole " -> "Bole"
}

func (in *createOrderRequest) Validate(v *validator.Validator) {
	v.Check(in.Area != "", "area", "must be provided")
	v.Check(validator.In(in.Area, delivery.ServedAreas...),
		"area", "must be a served delivery area")

	v.Check(len(in.DishIDs) > 0, "dish_ids", "must not be empty")
	v.Check(len(in.DishIDs) <= 50, "dish_ids", "must not contain more than 50 items")
	v.Check(validator.Unique(in.DishIDs), "dish_ids", "must not contain duplicates")
}

type customerOrderPatch struct {
	Status *string `json:"status"`
}

type restaurantOrderPatch struct {
	Status *string `json:"status"`
}

type courierOrderPatch struct {
	Status *string `json:"status"`
}

func validateOrderStatus(v *validator.Validator, status *string) {
	v.Check(status != nil, "status", "must be provided")
	if status != nil {
		_, err := order.ParseStatus(*status)
		v.Check(err == nil, "status", "must be one of placed, accepted, cooking, on_the_way, delivered, cancelled")
	}
}

func (in *customerOrderPatch) Validate(v *validator.Validator)   { validateOrderStatus(v, in.Status) }
func (in *restaurantOrderPatch) Validate(v *validator.Validator) { validateOrderStatus(v, in.Status) }
func (in *courierOrderPatch) Validate(v *validator.Validator)    { validateOrderStatus(v, in.Status) }

// listOrders: GET /v1/orders
//
//	@Summary		List orders for the caller
//	@Description	Returns one page of orders (newest first) scoped to the authenticated user's role.
//	@Tags			orders
//	@Security		BearerAuth
//	@Produce		json
//	@Param			status	query		string	false	"Filter by status"
//	@Param			page	query		int		false	"Page number"	default(1)	minimum(1)
//	@Param			limit	query		int		false	"Page size"		default(20)	minimum(1)	maximum(100)
//	@Success		200		{object}	OrderListResponse
//	@Failure		400		{object}	ErrorResponse	"Unusable page, limit or status"
//	@Failure		401		{object}	ErrorResponse	"Missing, invalid or expired access token"
//	@Failure		403		{object}	ErrorResponse	"Unknown role"
//	@Failure		500		{object}	ErrorResponse
//	@Router			/v1/orders [get]
func (app *application) listOrders(w http.ResponseWriter, r *http.Request) {
	claims := claimsFrom(r)
	if claims == nil {
		app.invalidToken(w)
		return
	}

	qs := r.URL.Query()
	page, limit, msg := readPage(qs)
	if msg != "" {
		app.badRequest(w, msg)
		return
	}

	var filter order.Filter
	if qs.Has("status") {
		st, err := order.ParseStatus(qs.Get("status"))
		if err != nil {
			app.badRequest(w, "status is not valid")
			return
		}
		filter.Status = &st
	}

	switch claims.Role {
	case user.RoleCustomer:
		filter.UserID = claims.Subject
	case user.RoleCourier:
		filter.CourierID = claims.Subject
	case user.RoleRestaurant:
		filter.RestaurantID = claims.Subject
	default:
		app.forbidden(w, "you do not have permission to access this resource")
		return
	}

	orders, total, err := app.orders.Page(filter, page, limit)
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, envelope{
		"data": orders,
		"meta": pageMeta(page, limit, total),
	})
}

// createOrder: POST /v1/orders
//
//	@Summary		Place an order
//	@Description	The order is placed for the authenticated customer; their phone number is
//	@Description	taken from their account. 1 to 50 distinct dish_ids.
//	@Tags			orders
//	@Security		BearerAuth
//	@Accept			json
//	@Produce		json
//	@Param			order	body		createOrderRequest	true	"Order to place"
//	@Success		201		{object}	OrderResponse		"Created; Location header points at the order"
//	@Failure		400		{object}	ErrorResponse		"Malformed JSON, unknown field, or body over 1 MB"
//	@Failure		401		{object}	ErrorResponse		"Missing, invalid or expired access token"
//	@Failure		403		{object}	ErrorResponse		"Caller is not a customer"
//	@Failure		422		{object}	ErrorResponse		"Validation failed; error.fields lists every failing field"
//	@Failure		429		{object}	ErrorResponse		"Rate limit exceeded"
//	@Failure		500		{object}	ErrorResponse
//	@Router			/v1/orders [post]
func (app *application) createOrder(w http.ResponseWriter, r *http.Request) {
	claims := claimsFrom(r) // set by requireAuth
	if claims == nil {
		app.invalidToken(w) // fail closed if the route was wired without requireAuth
		return
	}

	// 1. PARSE
	var in createOrderRequest
	if err := readJSON(w, r, &in); err != nil {
		app.badRequest(w, "malformed JSON body")
		return
	}

	// 2. VALIDATE
	in.normalise()
	v := validator.New()
	in.Validate(v)
	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}

	// 3. ACT
	u, err := app.users.ByID(claims.Subject)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	items := make([]menu.Dish, 0, len(in.DishIDs))
	for _, id := range in.DishIDs {
		d, err := app.dishes.ByID(id)
		if err != nil {
			if errors.Is(err, menu.ErrNotFound) {
				err = &validator.Error{Fields: map[string]string{
					"dish_ids": "dish " + id + " does not exist",
				}}
			}
			app.handleError(w, r, err)
			return
		}
		items = append(items, d)
	}

	o := order.New(u.ID, in.Area, u.Phone, items) // identity from the token, phone from the account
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

// showOrder: GET /v1/orders/{id}
//
//	@Summary		Fetch one order
//	@Description	Never cached (Cache-Control: no-store). Returns 404 if the order does not exist or belongs to someone else.
//	@Tags			orders
//	@Security		BearerAuth
//	@Produce		json
//	@Param			id	path		string	true	"Order ID"	example(o-1a2b)
//	@Success		200	{object}	OrderResponse
//	@Failure		401	{object}	ErrorResponse	"Missing, invalid or expired access token"
//	@Failure		404	{object}	ErrorResponse	"No such order, or malformed id"
//	@Failure		500	{object}	ErrorResponse
//	@Router			/v1/orders/{id} [get]
func (app *application) showOrder(w http.ResponseWriter, r *http.Request) {
	claims := claimsFrom(r)
	if claims == nil {
		app.invalidToken(w)
		return
	}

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
	if !canView(claims, o) {
		app.notFound(w, "order not found")
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, envelope{"data": o})
}

// updateOrder: PATCH /v1/orders/{id}
//
//	@Summary		Advance an order's status
//	@Description	Only "status" is accepted. Role and ownership rules apply.
//	@Tags			orders
//	@Security		BearerAuth
//	@Accept			json
//	@Produce		json
//	@Param			id		path		string					true	"Order ID"
//	@Param			status	body		customerOrderPatch		true	"New status"
//	@Success		200		{object}	OrderResponse
//	@Failure		400		{object}	ErrorResponse	"Malformed JSON or unknown field"
//	@Failure		401		{object}	ErrorResponse	"Missing, invalid or expired access token"
//	@Failure		403		{object}	ErrorResponse	"Caller may view the order but cannot set this status"
//	@Failure		404		{object}	ErrorResponse	"No such order"
//	@Failure		409		{object}	ErrorResponse	"Transition not allowed"
//	@Failure		422		{object}	ErrorResponse	"status missing or not a valid status"
//	@Failure		429		{object}	ErrorResponse	"Rate limit exceeded"
//	@Failure		500		{object}	ErrorResponse
//	@Router			/v1/orders/{id} [patch]
func (app *application) updateOrder(w http.ResponseWriter, r *http.Request) {
	claims := claimsFrom(r)
	if claims == nil {
		app.invalidToken(w)
		return
	}

	id, err := readID(r)
	if err != nil {
		app.notFound(w, "order not found")
		return
	}

	var statusPtr *string
	v := validator.New()
	switch claims.Role {
	case user.RoleCustomer:
		var in customerOrderPatch
		if err := readJSON(w, r, &in); err != nil {
			app.badRequest(w, "malformed JSON body")
			return
		}
		in.Validate(v)
		statusPtr = in.Status
	case user.RoleRestaurant:
		var in restaurantOrderPatch
		if err := readJSON(w, r, &in); err != nil {
			app.badRequest(w, "malformed JSON body")
			return
		}
		in.Validate(v)
		statusPtr = in.Status
	case user.RoleCourier:
		var in courierOrderPatch
		if err := readJSON(w, r, &in); err != nil {
			app.badRequest(w, "malformed JSON body")
			return
		}
		in.Validate(v)
		statusPtr = in.Status
	default:
		app.forbidden(w, "you do not have permission to perform this action")
		return
	}

	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}

	next, err := order.ParseStatus(*statusPtr) // safe: Validate already accepted it
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	o, err := app.orders.ByID(id)
	if err != nil {
		app.handleError(w, r, err)
		return
	}
	if !canView(claims, o) {
		app.notFound(w, "order not found")
		return
	}
	if !canModify(claims, o, next) {
		app.forbidden(w, "you do not have permission to perform this action")
		return
	}

	o, err = app.orders.UpdateStatus(id, next)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, envelope{"data": o})
}
