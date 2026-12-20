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

	// auth
	mux.HandleFunc("POST /v1/auth/login", app.login)
	mux.HandleFunc("POST /v1/auth/refresh", app.refresh)

	// orders
	mux.Handle("POST /v1/orders", app.requireAuth(http.HandlerFunc(app.createOrder)))
	mux.HandleFunc("GET /v1/orders/{id}", app.showOrder) // stays public until Day 62
	mux.Handle("PATCH /v1/orders/{id}", app.requireAuth(http.HandlerFunc(app.updateOrder)))

	mux.HandleFunc("/", app.notFoundRoute)

	// MIDDLEWARE ORDER (first = outermost = runs first on the way in):
	//  1. recoverPanic  NON-NEGOTIABLE: must catch a panic from any wrapper below it
	//  2. requestID     everything below (log line, error response) needs the id
	//  3. logRequest    should see every request, including ones later wrappers reject
	//  4. secureHeaders cheap, unconditional, must run before anything writes a response
	//  5. enableCORS    answers preflights before routing, so OPTIONS never reaches a handler
	//  later: rateLimit (Day 63, after logging); requireAuth (Day 61) goes PER ROUTE, not here
	return chain(mux,
		app.recoverPanic,
		app.requestID,
		app.logRequest,
		secureHeaders,
		app.enableCORS,
	)

}

func (app *application) notFoundRoute(w http.ResponseWriter, r *http.Request) {
	app.notFound(w, "the requested resource was not found")
}
