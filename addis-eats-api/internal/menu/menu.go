package menu

import "errors"

// SortFields is the whitelist of values the ?sort= parameter may take.
var SortFields = []string{"name", "-name", "price", "-price"}

// Query is the filter + sort the handler hands to the store.
// Fasting is a pointer so "not provided" (nil) differs from "false".
type Query struct {
	Fasting *bool
	Sort    string
}

// Dish is what the kitchen knows about
type Dish struct {
	ID           string `json:"id"`
	RestaurantID string `json:"restaurant_id"`
	Name         string `json:"name"`
	PriceSantim  int    `json:"price_santim"`
	IsFasting    bool   `json:"is_fasting"`
	Note         string `json:"note,omitempty"`
	ImageURL     string `json:"image_url,omitempty"`
	ImageKey     string `json:"-"`
	ImageType    string `json:"-"`
	internal     string // lowercase = never sent to the customer
}

// ErrNotFound is a sentinel error — the kitchen's way of saying "we don't have that"
var ErrNotFound = errors.New("dish not found")

// DishStore defines menu persistence operations.
type DishStore interface {
	All() ([]Dish, error)
	ByID(id string) (Dish, error)
	Page(q Query, page, limit int) ([]Dish, int, error)
	Create(d *Dish) error
	Update(d Dish) (Dish, error)
}
