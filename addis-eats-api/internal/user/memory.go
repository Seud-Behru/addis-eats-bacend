package user

// memoryStore is read-only after construction (registration is out of scope),
// so it needs no mutex.
type memoryStore struct {
	byID    map[string]User
	byPhone map[string]User
}

// NewMemoryStore seeds three DEMO users: a customer, a courier and a restaurant.
// These passwords are for development only. Note that decision in the README.
func NewMemoryStore() (Store, error) {
	seed := []struct {
		id, phone, password string
		role                Role
	}{
		{"u-almaz", "0911223344", "almaz-password-1", RoleCustomer},
		{"u-dawit", "0712345678", "dawit-password-1", RoleCourier},
		{"u-kategna", "0922334455", "kategna-password-1", RoleRestaurant},
	}

	s := &memoryStore{
		byID:    make(map[string]User),
		byPhone: make(map[string]User),
	}

	for _, sd := range seed {
		hash, err := HashPassword(sd.password)
		if err != nil {
			return nil, err
		}
		u := User{ID: sd.id, Phone: sd.phone, Role: sd.role, PasswordHash: hash}
		s.byID[u.ID] = u
		s.byPhone[u.Phone] = u
	}
	return s, nil
}

func (s *memoryStore) ByPhone(phone string) (User, error) {
	u, ok := s.byPhone[phone]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

func (s *memoryStore) ByID(id string) (User, error) {
	u, ok := s.byID[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}
