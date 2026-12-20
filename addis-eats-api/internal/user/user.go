package user

import (
	"errors"

	"golang.org/x/crypto/bcrypt"
)

// Role is a named type, so a typo like user.RoleCustmer is a COMPILE error
// instead of a silent authorisation hole tomorrow.
type Role string

const (
	RoleCustomer   Role = "customer"
	RoleCourier    Role = "courier"
	RoleRestaurant Role = "restaurant"
)

var ErrNotFound = errors.New("user not found")

// User never leaves the server as JSON by accident:
// json:"-" keeps the phone and the hash out of any encoder.
// (The slide uses a redacting Phone type from Day 60's homework; a plain string
// with json:"-" gives the same protection for the response bodies.)
type User struct {
	ID           string `json:"id"`
	Phone        string `json:"-"`
	Role         Role   `json:"role"`
	PasswordHash []byte `json:"-"`
}

// Store is the seam: in-memory today, a PostgreSQL table in Module 5.
type Store interface {
	ByPhone(phone string) (User, error)
	ByID(id string) (User, error)
}

// HashPassword is the ONLY place a plaintext password is handled.
// bcrypt is deliberately slow (cost 10, roughly 60 ms) and salts for you.
func HashPassword(plaintext string) ([]byte, error) {
	return bcrypt.GenerateFromPassword([]byte(plaintext), bcrypt.DefaultCost)
}

// PasswordMatches compares in constant time. The error is always the same
// kind of failure, so we only report true/false.
func (u User) PasswordMatches(plaintext string) bool {
	return bcrypt.CompareHashAndPassword(u.PasswordHash, []byte(plaintext)) == nil
}

// dummyHash lets the "unknown phone" path spend the same time as a real check.
var dummyHash = mustHash("a-password-nobody-will-ever-have")

func mustHash(pw string) []byte {
	h, err := HashPassword(pw)
	if err != nil {
		panic(err) // only possible for a >72 byte password; this one is constant
	}
	return h
}

// BurnTime does one bcrypt comparison and throws the answer away.
// Without it, "unknown phone" returns instantly and "wrong password" takes
// ~60 ms, and that difference is measurable.
func BurnTime(plaintext string) {
	_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(plaintext))
}
