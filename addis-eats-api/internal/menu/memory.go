package menu

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// memoryStore holds dishes in a slice guarded by a RWMutex.
type memoryStore struct {
	mu     sync.RWMutex
	dishes []Dish
}

// NewMemoryStore builds the store with the eight dishes
func NewMemoryStore() *memoryStore {
	return &memoryStore{
		dishes: []Dish{
			{ID: "d1", RestaurantID: "u-kategna", Name: "Shiro", PriceSantim: 12000, IsFasting: true},
			{ID: "d2", RestaurantID: "u-kategna", Name: "Doro Wat", PriceSantim: 25000, IsFasting: false},
			{ID: "d3", RestaurantID: "u-kategna", Name: "Kitfo", PriceSantim: 30000, IsFasting: false},
			{ID: "d4", RestaurantID: "u-kategna", Name: "Misir Wat", PriceSantim: 10000, IsFasting: true},
			{ID: "d5", RestaurantID: "u-kategna", Name: "Gomen", PriceSantim: 8000, IsFasting: true},
			{ID: "d6", RestaurantID: "u-kategna", Name: "Tibs", PriceSantim: 22000, IsFasting: false},
			{ID: "d7", RestaurantID: "u-kategna", Name: "Injera", PriceSantim: 500, IsFasting: true},
			{ID: "d8", RestaurantID: "u-kategna", Name: "Tej", PriceSantim: 15000, IsFasting: false},
		},
	}
}

// All returns every dish
func (s *memoryStore) All() ([]Dish, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]Dish, len(s.dishes))
	copy(out, s.dishes)
	return out, nil
}

// ByID finds one dish by ID
func (s *memoryStore) ByID(id string) (Dish, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, d := range s.dishes {
		if d.ID == id {
			return d, nil
		}
	}
	return Dish{}, ErrNotFound
}

// Create assigns a new ID and appends the dish.
func (s *memoryStore) Create(d *Dish) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	d.ID = fmt.Sprintf("d%d", len(s.dishes)+1)
	s.dishes = append(s.dishes, *d)
	return nil
}

// Update replaces an existing dish by ID.
func (s *memoryStore) Update(d Dish) (Dish, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.dishes {
		if s.dishes[i].ID == d.ID {
			s.dishes[i] = d
			return d, nil
		}
	}
	return Dish{}, ErrNotFound
}

// Page applies the filter, sorts, then returns one page plus the total number
// of dishes that matched BEFORE paging (the handler needs it for meta.pages).
func (s *memoryStore) Page(q Query, page, limit int) ([]Dish, int, error) {
	if page < 1 || limit < 1 {
		return nil, 0, errors.New("page and limit must be positive")
	}

	s.mu.RLock()
	// 1. FILTER into a fresh slice — never sort or modify s.dishes itself.
	filtered := make([]Dish, 0, len(s.dishes))
	for _, d := range s.dishes {
		if q.Fasting != nil && d.IsFasting != *q.Fasting {
			continue
		}
		filtered = append(filtered, d)
	}
	s.mu.RUnlock()

	// 2. SORT (stable, so equal prices keep a predictable order)
	switch q.Sort {
	case "name":
		slices.SortStableFunc(filtered, func(a, b Dish) int { return strings.Compare(a.Name, b.Name) })
	case "-name":
		slices.SortStableFunc(filtered, func(a, b Dish) int { return strings.Compare(b.Name, a.Name) })
	case "price":
		slices.SortStableFunc(filtered, func(a, b Dish) int { return cmp.Compare(a.PriceSantim, b.PriceSantim) })
	case "-price":
		slices.SortStableFunc(filtered, func(a, b Dish) int { return cmp.Compare(b.PriceSantim, a.PriceSantim) })
	}

	// 3. PAGE
	total := len(filtered)
	if page > (total+limit-1)/limit { // past the last page (also covers total == 0)
		return []Dish{}, total, nil
	}
	start := (page - 1) * limit
	end := min(start+limit, total)
	return filtered[start:end], total, nil
}
