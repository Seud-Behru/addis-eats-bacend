package main

import "net/http"

// routes returns the mux with every route registered
func (app *application) routes() http.Handler {
	mux := http.NewServeMux()

	// infrastructure probe: deliberately NOT versioned
	mux.HandleFunc("GET /health", app.health)

	// dishes — plural noun, never a verb
	mux.HandleFunc("GET /v1/dishes", app.listDishes)
	mux.HandleFunc("GET /v1/dishes/{id}", app.showDish)

	// orders
	mux.HandleFunc("POST /v1/orders", app.createOrder)
	mux.HandleFunc("GET /v1/orders/{id}", app.showOrder) // was "GET/orders/{id}" — missing space
	mux.HandleFunc("PATCH /v1/orders/{id}", app.updateOrder)

	mux.HandleFunc("/", app.notFoundRoute)
	return mux
}

func (app *application) notFoundRoute(w http.ResponseWriter, r *http.Request) {
	app.notFound(w, "the requested resource was not found")
}