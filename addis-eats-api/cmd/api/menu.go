package main

import (
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"net/http"
)

// @Summary      Health check
// @Description  Liveness probe for platforms and load balancers. Not versioned.
// @Tags         system
// @Produce      plain
// @Success      200  {string}  string  "ok"
// @Router       /health [get]
func (app *application) health(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte("ok"))
}

// @Summary      List dishes
// @Description  Returns one page of dishes, optionally filtered by fasting status.
// @Description  limit defaults to 20 and is clamped to 100. The response carries
// @Description  Cache-Control and an ETag; send If-None-Match to receive 304.
// @Tags         dishes
// @Produce      json
// @Param        fasting  query     bool    false  "Only fasting (true) or non-fasting (false) dishes"
// @Param        sort     query     string  false  "Sort order"  Enums(name,-name,price,-price)  default(name)
// @Param        page     query     int     false  "Page number"  default(1)  minimum(1)
// @Param        limit    query     int     false  "Page size"    default(20)  minimum(1)  maximum(100)
// @Success      200  {object}  DishListResponse
// @Failure      400  {object}  ErrorResponse  "Unusable page, limit, sort or fasting value"
// @Failure      500  {object}  ErrorResponse
// @Router       /v1/dishes [get]
func (app *application) listDishes(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()

	page, err := readInt(qs, "page", 1)
	if err != nil || page < 1 {
		app.badRequest(w, "page must be a positive number")
		return
	}

	limit, err := readInt(qs, "limit", 20)
	if err != nil || limit < 1 {
		app.badRequest(w, "limit must be a positive number")
		return
	}
	limit = min(limit, 100) // clamp, never refuse silently

	sort, ok := readSort(qs, menu.SortFields, "name")
	if !ok {
		app.badRequest(w, "sort must be one of: name, -name, price, -price")
		return
	}

	filter := menu.Query{Sort: sort}
	if qs.Has("fasting") { // present but unreadable must NOT be silently ignored
		fasting, ok := readBool(qs, "fasting")
		if !ok {
			app.badRequest(w, "fasting must be true or false")
			return
		}
		filter.Fasting = &fasting
	}

	// filter + sort + page happen INSIDE the store, never as slicing in the handler
	dishes, total, err := app.dishes.Page(filter, page, limit)
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	body := envelope{
		"data": dishes,
		"meta": envelope{
			"page":  page,
			"limit": limit,
			"total": total,
			"pages": (total + limit - 1) / limit,
		},
	}

	if err := writeCachedJSON(w, r, body, "public, max-age=60"); err != nil {
		app.serverError(w, r, err)
	}
}

// showDish returns one dish by ID: GET /v1/dishes/{id}
// @Summary      Fetch one dish
// @Tags         dishes
// @Produce      json
// @Param        id   path      string  true  "Dish ID"  example(d1)
// @Success      200  {object}  DishResponse
// @Failure      404  {object}  ErrorResponse  "No such dish, or malformed id"
// @Failure      500  {object}  ErrorResponse
// @Router       /v1/dishes/{id} [get]
func (app *application) showDish(w http.ResponseWriter, r *http.Request) {
	id, err := readID(r)
	if err != nil {
		app.notFound(w, "dish not found")
		return
	}

	dish, err := app.dishes.ByID(id)
	if err != nil {
		app.handleError(w, r, err) // menu.ErrNotFound -> 404, anything else -> 500
		return
	}

	if err := writeCachedJSON(w, r, envelope{"data": dish}, "public, max-age=60"); err != nil {
		app.serverError(w, r, err)
	}
}