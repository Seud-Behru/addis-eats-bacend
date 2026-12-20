package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"https/github.com/Seud-Behru/addis-eats-bacend/internal/user"
)

func claimsFor(exp time.Time, iss, aud string) Claims {
	rc := jwt.RegisteredClaims{
		Subject:  "u-1",
		Issuer:   iss,
		Audience: jwt.ClaimStrings{aud},
		IssuedAt: jwt.NewNumericDate(time.Now()),
	}
	if !exp.IsZero() { // zero = "no exp claim at all"
		rc.ExpiresAt = jwt.NewNumericDate(exp)
	}
	return Claims{Role: user.RoleCustomer, RegisteredClaims: rc}
}

func sign(t *testing.T, secret string, c Claims) string {
	t.Helper()
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestVerifyAcceptsAGoodToken(t *testing.T) {
	svc := NewService(strings.Repeat("s", 32), NewRefreshStore())

	raw, err := svc.NewAccessToken(user.User{ID: "u-1", Role: user.RoleCourier})
	if err != nil {
		t.Fatal(err)
	}

	claims, err := svc.Verify(raw)
	if err != nil {
		t.Fatalf("a freshly issued token must verify: %v", err)
	}
	if claims.Subject != "u-1" || claims.Role != user.RoleCourier {
		t.Errorf("got sub=%q role=%q", claims.Subject, claims.Role)
	}
}

func TestVerifyRejectsBadTokens(t *testing.T) {
	secret := strings.Repeat("s", 32)
	svc := NewService(secret, NewRefreshStore())

	future := time.Now().Add(time.Hour)
	past := time.Now().Add(-time.Minute)

	none, err := jwt.NewWithClaims(jwt.SigningMethodNone, claimsFor(future, Issuer, Audience)).
		SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatal(err)
	}

	cases := map[string]string{
		"wrong secret":   sign(t, strings.Repeat("x", 32), claimsFor(future, Issuer, Audience)),
		"expired":        sign(t, secret, claimsFor(past, Issuer, Audience)),
		"wrong issuer":   sign(t, secret, claimsFor(future, "somebody-else", Audience)),
		"wrong audience": sign(t, secret, claimsFor(future, Issuer, "somebody-else")),
		"no expiry":      sign(t, secret, claimsFor(time.Time{}, Issuer, Audience)),
		"alg none":       none, // the classic attack: unsigned token
		"rubbish":        "not.a.jwt",
		"empty":          "",
	}

	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := svc.Verify(raw); !errors.Is(err, ErrInvalidToken) {
				t.Errorf("got %v, want ErrInvalidToken", err)
			}
		})
	}
}

func TestRefreshTokenIsSingleUseAndStoredHashed(t *testing.T) {
	s := NewRefreshStore()

	raw, err := s.Issue("u-1")
	if err != nil {
		t.Fatal(err)
	}

	for key := range s.byHash {
		if key == raw {
			t.Fatal("the raw refresh token must never be a key in the store")
		}
	}

	rt, err := s.Consume(raw)
	if err != nil || rt.UserID != "u-1" {
		t.Fatalf("first use must work: %v %+v", err, rt)
	}
	if _, err := s.Consume(raw); !errors.Is(err, ErrInvalidToken) {
		t.Error("second use must fail: rotation")
	}
}
