package main

import "net/http"

// routes returns the mux with every route registered
func (app *application) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", app.health)

	//menu
	mux.HandleFunc("GET /menu", app.listDishes)
	mux.HandleFunc("GET /menu/{id}", app.showDish)

	//orders
	mux.HandleFunc("POST /order", app.createOrder)
	mux.HandleFunc("GET/orders/{id}", app.showOrder)

	// POST /menu → 405 automatically (no code needed)
    mux.HandleFunc("/", app.notFoundRoute)
	return mux
}

func (app *application) notFoundRoute(w http.ResponseWriter, r *http.Request){
	app.notFound(w, "the requested resource was not found")
}