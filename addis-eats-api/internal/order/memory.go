package order

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

type Store interface {
	Create(o *Order) error
	ByID(id string) (Order, error)
	UpdateStatus(id string, newStatus Status) (Order, error)
	Page(filter Filter, page, limit int) ([]Order, int, error)
}

type MemoryStore struct {
	mu     sync.RWMutex
	orders map[string]*Order
	ids    []string
}

func NewMemoryStore() Store {
	return &MemoryStore{
		orders: make(map[string]*Order),
	}
}

// newID generates cryptographically random hex IDs (`o-a1b2`).
// SECURITY NOTE: Avoid sequential integer IDs (1, 2, 3). Sequential IDs create
// Insecure Direct Object Reference (IDOR) vulnerabilities where attackers iterate through order IDs.
func newID() string {
	b := make([]byte, 2)
	_, _ = rand.Read(b)
	return fmt.Sprintf("o-%s", hex.EncodeToString(b))
}

func (s *MemoryStore) Create(o *Order) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	o.ID = newID()
	o.PlacedAt = time.Now().UTC()
	s.orders[o.ID] = o
	s.ids = append(s.ids, o.ID)
	return nil
}

func (s *MemoryStore) ByID(id string) (Order, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	o, ok := s.orders[id]
	if !ok {
		return Order{}, ErrNotFound
	}
	return *o, nil
}

// UpdateStatus validates transitions and mutates order status atomically under a write-lock.
func (s *MemoryStore) UpdateStatus(id string, newStatus Status) (Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	o, ok := s.orders[id]
	if !ok {
		return Order{}, ErrNotFound
	}

	// Verify workflow transition rules
	if !o.Status.CanTransitionTo(newStatus) {
		return Order{}, fmt.Errorf("cannot transition from %s to %s: %w", o.Status, newStatus, ErrIllegalTransition)
	}

	o.Status = newStatus
	return *o, nil
}

// Page filters orders inside the store and returns one page (newest first) plus total matches.
func (s *MemoryStore) Page(filter Filter, page, limit int) ([]Order, int, error) {
	if page < 1 || limit < 1 {
		return nil, 0, errors.New("page and limit must be positive")
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	matched := make([]Order, 0)
	for i := len(s.ids) - 1; i >= 0; i-- {
		o := s.orders[s.ids[i]]
		if filter.Status != nil && o.Status != *filter.Status {
			continue
		}
		if filter.UserID != "" && o.UserID != filter.UserID {
			continue
		}
		if filter.CourierID != "" && o.CourierID != filter.CourierID {
			continue
		}
		if filter.RestaurantID != "" && !o.HasRestaurant(filter.RestaurantID) {
			continue
		}
		matched = append(matched, *o)
	}

	total := len(matched)
	if page > (total+limit-1)/limit {
		return []Order{}, total, nil
	}
	start := (page - 1) * limit
	end := min(start+limit, total)
	return matched[start:end], total, nil
}
