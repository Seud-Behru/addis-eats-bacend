package order

import (
	"errors"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/delivery"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"time"
)

var (
	ErrEmptyOrder = errors.New("order must contain at least one item")
	ErrNotFound   = errors.New("order not found")
)

type Order struct {
	ID          string      `json:"id"`
	UserID      string      `json:"user_id"`              // NEW: who placed it (from the token)
	CourierID   string      `json:"courier_id,omitempty"` // NEW: assigned courier (used from Day 62)
	Area        string      `json:"area"`
	Phone       string      `json:"phone"`
	Items       []menu.Dish `json:"items"`
	Status      Status      `json:"status" swaggertype:"string" enums:"placed,accepted,cooking,on_the_way,delivered,cancelled"`
	TotalSantim int         `json:"total_santim"` // Money remains integer santim across calculation and output
	PlacedAt    time.Time   `json:"placed_at"`
}

// Filter scopes order queries inside the store.
type Filter struct {
	Status       *Status
	UserID       string
	CourierID    string
	RestaurantID string
}

func New(userID, area, phone string, items []menu.Dish) Order { // userID is NEW
	return Order{
		UserID: userID,
		Area:   area,
		Phone:  phone,
		Items:  items,
		Status: StatusPlaced,
	}
}

// HasRestaurant reports whether the order contains at least one dish owned by restaurantID.
func (o Order) HasRestaurant(restaurantID string) bool {
	if restaurantID == "" {
		return false
	}
	for _, item := range o.Items {
		if item.RestaurantID == restaurantID {
			return true
		}
	}
	return false
}

// ComputeTotal calculates pricing, 5% service fees, and delivery fees.
// TEACHING NOTE: Pricing logic is calculated on the server using validated dish data.
// Clients must never supply item prices or totals in request payloads.
func (o *Order) ComputeTotal() (int, error) {
	if len(o.Items) == 0 {
		return 0, ErrEmptyOrder
	}

	subtotal := 0
	for _, item := range o.Items {
		subtotal += item.PriceSantim
	}

	serviceFee := int(float64(subtotal) * 0.05)

	deliveryFee := 0
	if subtotal < 50000 { // Free delivery for subtotals >= 50,000 santim (500 ETB)
		fee, err := delivery.FeeSantim(o.Area)
		if err != nil {
			return 0, err
		}
		deliveryFee = fee
	}

	o.TotalSantim = subtotal + serviceFee + deliveryFee
	return o.TotalSantim, nil
}
