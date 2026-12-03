package main

import (
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"net/http"
)

// health is a simple "are we alive?" check
func (app *application) health(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte("ok"))
}

// listDishes returns one page of dishes: GET /v1/dishes?fasting=&sort=&page=&limit=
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
		app.serverError(w, err)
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
		app.serverError(w, err)
	}
}

// showDish returns one dish by ID: GET /v1/dishes/{id}
// showDish returns one dish by ID: GET /v1/dishes/{id}
func (app *application) showDish(w http.ResponseWriter, r *http.Request) {
	id, err := readID(r)
	if err != nil {
		app.notFound(w, "dish not found")
		return
	}

	dish, err := app.dishes.ByID(id)
	if err != nil {
		app.handleError(w, err) // menu.ErrNotFound -> 404, anything else -> 500
		return
	}

	if err := writeCachedJSON(w, r, envelope{"data": dish}, "public, max-age=60"); err != nil {
		app.serverError(w, err)
	}
}