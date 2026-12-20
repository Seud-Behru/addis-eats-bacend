package main

import (
	"errors"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/delivery"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/order"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/storage"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/upload"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/user"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/validator"
	"net/http"
	"runtime/debug"
	"strconv"
)

// serverError is the ONE place a 500 is logged.
func (app *application) serverError(w http.ResponseWriter, r *http.Request, err error) {
	loggerFrom(r).Error("server error",
		"err", err, // an attribute, never glued into the message
		"method", r.Method,
		"path", r.URL.Path,
		"trace", string(debug.Stack())) // the stack goes on Error lines ONLY

	writeError(w, http.StatusInternalServerError, "internal error") // log the detail, return the summary
}

func (app *application) notFound(w http.ResponseWriter, msg string) {
	writeError(w, http.StatusNotFound, msg)
}

func (app *application) badRequest(w http.ResponseWriter, msg string) {
	writeError(w, http.StatusBadRequest, msg)
}

func (app *application) conflict(w http.ResponseWriter, msg string) {
	writeError(w, http.StatusConflict, msg)
}

func (app *application) forbidden(w http.ResponseWriter, msg string) {
	writeError(w, http.StatusForbidden, msg)
}

func (app *application) rateLimited(w http.ResponseWriter, retryAfterSeconds int) {
	if retryAfterSeconds < 1 {
		retryAfterSeconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds))
	writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
}

func (app *application) payloadTooLarge(w http.ResponseWriter, msg string) {
	writeError(w, http.StatusRequestEntityTooLarge, msg)
}

func (app *application) unsupportedMediaType(w http.ResponseWriter, msg string) {
	writeError(w, http.StatusUnsupportedMediaType, msg)
}

// failedValidation answers 422 with every failing field at once.
// Keys are JSON names ("dish_ids"), values complete the sentence "this field ...".
func (app *application) failedValidation(w http.ResponseWriter, fields map[string]string) {
	writeJSON(w, http.StatusUnprocessableEntity, envelope{
		"error": map[string]any{
			"message": "the request was not valid",
			"fields":  fields,
		},
	})
}

// invalidCredentials: a failed LOGIN or REFRESH. Always the same status and body.
func (app *application) invalidCredentials(w http.ResponseWriter) {
	writeError(w, http.StatusUnauthorized, "invalid credentials")
}

// invalidToken: a missing, malformed, expired or forged access token.
// Same 401 and same body for every cause, so an attacker cannot narrow it down.
func (app *application) invalidToken(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeError(w, http.StatusUnauthorized, "invalid or missing authentication token")
}

// handleError is the ONE place an error value becomes an HTTP status.
// 4xx = the client's problem (not logged); 5xx = ours (logged).
func (app *application) handleError(w http.ResponseWriter, r *http.Request, err error) {
	var vErr *validator.Error

	switch {
	case errors.As(err, &vErr):
		app.failedValidation(w, vErr.Fields) // 422
	case errors.Is(err, delivery.ErrUnservedArea):
		app.failedValidation(w, map[string]string{"area": "must be a served delivery area"}) // 422
	case errors.Is(err, order.ErrEmptyOrder):
		app.failedValidation(w, map[string]string{"dish_ids": "must not be empty"}) // 422
	case errors.Is(err, menu.ErrNotFound):
		app.notFound(w, "dish not found") // 404
	case errors.Is(err, order.ErrNotFound):
		app.notFound(w, "order not found") // 404
	case errors.Is(err, order.ErrIllegalTransition):
		app.conflict(w, "that transition is not allowed") // 409
	case errors.Is(err, user.ErrNotFound):
		app.invalidToken(w) // a valid token for an account that no longer exists
	case errors.Is(err, upload.ErrTooLarge):
		app.payloadTooLarge(w, err.Error()) // 413
	case errors.Is(err, upload.ErrDisallowedType):
		app.unsupportedMediaType(w, err.Error()) // 415
	case errors.Is(err, upload.ErrBadDimensions):
		app.failedValidation(w, map[string]string{"file": err.Error()}) // 422
	case errors.Is(err, upload.ErrBadMultipart):
		app.badRequest(w, err.Error()) // 400
	case errors.Is(err, storage.ErrNotFound):
		app.notFound(w, "image not found") // 404
	default:
		app.serverError(w, r, err) // 500 — an unmapped error is loud, never silent
	}
}
