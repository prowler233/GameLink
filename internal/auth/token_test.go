package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestTokens(t *testing.T) {
	tokens := Tokens{Secret: []byte("test-secret-at-least-thirty-two-bytes"), TTL: time.Hour}
	raw, err := tokens.Issue(42)
	if err != nil {
		t.Fatal(err)
	}
	claims, id, err := tokens.Parse(raw)
	if err != nil || id != 42 || claims.ID == "" {
		t.Fatalf("roundtrip: %d %v", id, err)
	}
	if _, _, err = (Tokens{Secret: []byte("a-different-secret")}).Parse(raw); err == nil {
		t.Fatal("accepted wrong key")
	}
	tests := []struct {
		name   string
		claims jwt.RegisteredClaims
		method jwt.SigningMethod
	}{
		{"expired", jwt.RegisteredClaims{Issuer: "gamelink", Audience: []string{"gamelink"}, Subject: "42", ID: "a", ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Minute))}, jwt.SigningMethodHS256},
		{"issuer", jwt.RegisteredClaims{Issuer: "other", Audience: []string{"gamelink"}, Subject: "42", ID: "a", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}, jwt.SigningMethodHS256},
		{"audience", jwt.RegisteredClaims{Issuer: "gamelink", Audience: []string{"other"}, Subject: "42", ID: "a", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}, jwt.SigningMethodHS256},
		{"missing-expiry", jwt.RegisteredClaims{Issuer: "gamelink", Audience: []string{"gamelink"}, Subject: "42", ID: "a"}, jwt.SigningMethodHS256},
		{"subject", jwt.RegisteredClaims{Issuer: "gamelink", Audience: []string{"gamelink"}, Subject: "0", ID: "a", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}, jwt.SigningMethodHS256},
		{"algorithm", jwt.RegisteredClaims{Issuer: "gamelink", Audience: []string{"gamelink"}, Subject: "42", ID: "a", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}, jwt.SigningMethodHS384},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			raw, e := jwt.NewWithClaims(test.method, test.claims).SignedString(tokens.Secret)
			if e != nil {
				t.Fatal(e)
			}
			if _, _, e = tokens.Parse(raw); e == nil {
				t.Fatal("accepted invalid token")
			}
		})
	}
}
