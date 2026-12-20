package auth

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"https/github.com/Seud-Behru/addis-eats-bacend/internal/user"
)

const (
	Issuer     = "addis-eats-api"
	Audience   = "addis-eats-clients"
	AccessTTL  = 15 * time.Minute
	RefreshTTL = 7 * 24 * time.Hour
)

// ErrInvalidToken is the ONLY error Verify returns, so a response can never
// tell an attacker which check failed.
var ErrInvalidToken = errors.New("invalid token")

// Claims = our custom claim (role) + the registered ones (sub, iss, aud, exp, iat…).
// A JWT is SIGNED, not encrypted: anyone can read these. Nothing private goes in here.
type Claims struct {
	Role user.Role `json:"role"`
	jwt.RegisteredClaims
}

// Pair is what login and refresh hand back.
type Pair struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int // access token lifetime in seconds
}

// Service signs and verifies tokens. HS256: one secret both signs and verifies,
// which is correct when one service does both.
type Service struct {
	secret []byte
	tokens *RefreshStore
}

func NewService(secret string, tokens *RefreshStore) *Service {
	return &Service{secret: []byte(secret), tokens: tokens}
}

// NewAccessToken issues a 15-minute HS256 token.
func (s *Service) NewAccessToken(u user.User) (string, error) {
	now := time.Now()

	claims := Claims{
		Role: u.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   u.ID, // the user id, never the phone number
			Issuer:    Issuer,
			Audience:  jwt.ClaimStrings{Audience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(AccessTTL)),
		},
	}

	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString(s.secret)
}

// NewPair issues an access token plus a stored, opaque refresh token.
func (s *Service) NewPair(u user.User) (Pair, error) {
	access, err := s.NewAccessToken(u)
	if err != nil {
		return Pair{}, err
	}

	refresh, err := s.tokens.Issue(u.ID)
	if err != nil {
		return Pair{}, err
	}

	return Pair{
		AccessToken:  access,
		RefreshToken: refresh,
		ExpiresIn:    int(AccessTTL.Seconds()),
	}, nil
}

// Verify checks signature, algorithm, issuer, audience and expiry.
// Every option below is load-bearing.
func (s *Service) Verify(raw string) (*Claims, error) {
	claims := &Claims{}

	tok, err := jwt.ParseWithClaims(raw, claims,
		func(t *jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), // pin the algorithm (blocks alg:none)
		jwt.WithIssuer(Issuer),                  // refuse a token meant for someone else
		jwt.WithAudience(Audience),
		jwt.WithExpirationRequired(), // a token with no exp would be valid forever
	)
	if err != nil || !tok.Valid || claims.Subject == "" {
		return nil, ErrInvalidToken // one error for every failure
	}
	return claims, nil
}
