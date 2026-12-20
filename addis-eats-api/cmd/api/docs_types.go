package main

import (
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/order"
)

// These types exist so swag can describe the responses. The handlers still
// send envelope{...}; the JSON they produce has exactly this shape.

type Meta struct {
	Page  int `json:"page"`
	Limit int `json:"limit"`
	Total int `json:"total"`
	Pages int `json:"pages"`
}

type DishListResponse struct {
	Data []menu.Dish `json:"data"`
	Meta Meta        `json:"meta"`
}

type DishResponse struct {
	Data menu.Dish `json:"data"`
}

type OrderResponse struct {
	Data order.Order `json:"data"`
}

type OrderListResponse struct {
	Data []order.Order `json:"data"`
	Meta Meta          `json:"meta"`
}

// ErrorBody is the one error object. "fields" is present only on 422.
type ErrorBody struct {
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}
