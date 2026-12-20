package main

import (
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/user"
	"net/http"
)

func (app *application) authed(h http.HandlerFunc) http.Handler {
	return app.requireAuth(h)
}

func (app *application) role(h http.HandlerFunc, roles ...user.Role) http.Handler {
	return app.requireAuth(app.requireRole(roles...)(h))
}

// routes returns the mux with every route registered
func (app *application) routes() http.Handler {
	mux := http.NewServeMux()

	// infrastructure probe: deliberately NOT versioned
	mux.HandleFunc("GET /health", app.health)

	// auth
	mux.Handle("POST /v1/auth/login", app.rateLimitAuth(http.HandlerFunc(app.login)))
	mux.Handle("POST /v1/auth/refresh", app.rateLimitAuth(http.HandlerFunc(app.refresh)))

	// dishes — plural noun, never a verb
	mux.HandleFunc("GET /v1/dishes", app.listDishes)
	mux.HandleFunc("GET /v1/dishes/{id}", app.showDish)
	mux.Handle("POST /v1/dishes", app.role(app.createDish, user.RoleRestaurant))
	mux.Handle("PATCH /v1/dishes/{id}", app.role(app.updateDish, user.RoleRestaurant))
	mux.Handle("POST /v1/dishes/{id}/image", app.role(app.uploadDishImage, user.RoleRestaurant))
	mux.HandleFunc("GET /v1/dishes/{id}/image", app.showDishImage)

	// orders
	mux.Handle("GET /v1/orders", app.authed(app.listOrders))
	mux.Handle("POST /v1/orders", app.role(app.createOrder, user.RoleCustomer))
	mux.Handle("GET /v1/orders/{id}", app.authed(app.showOrder))
	mux.Handle("PATCH /v1/orders/{id}", app.authed(app.updateOrder))

	mux.HandleFunc("/", app.notFoundRoute)

	// MIDDLEWARE ORDER (first = outermost = runs first on the way in):
	//  1. recoverPanic  NON-NEGOTIABLE: must catch a panic from any wrapper below it
	//  2. requestID     everything below (log line, error response) needs the id
	//  3. logRequest    should see every request, including ones later wrappers reject
	//  4. rateLimit     token bucket per user id or client IP
	//  5. secureHeaders cheap, unconditional, must run before anything writes a response
	//  6. enableCORS    answers preflights before routing, so OPTIONS never reaches a handler
	//  requireAuth / requireRole go PER ROUTE, not here
	return chain(mux,
		app.recoverPanic,
		app.requestID,
		app.logRequest,
		app.rateLimit,
		secureHeaders,
		app.enableCORS,
	)

}

func (app *application) notFoundRoute(w http.ResponseWriter, r *http.Request) {
	app.notFound(w, "the requested resource was not found")
}
