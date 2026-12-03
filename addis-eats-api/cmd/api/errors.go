package main

import (
	"errors"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/delivery"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/order"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/validator"
	"net/http"
)

func (app *application) serverError(w http.ResponseWriter, err error) {
	app.logger.Println(err) // full detail; the client only gets a generic sentence
	writeError(w, http.StatusInternalServerError, "internal error")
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

// handleError is the ONE place an error value becomes an HTTP status.
// 4xx = the client's problem (not logged); 5xx = ours (logged).
func (app *application) handleError(w http.ResponseWriter, err error) {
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
	default:
		app.serverError(w, err) // 500 — an unmapped error is loud, never silent
	}
}