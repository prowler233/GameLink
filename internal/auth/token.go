package auth

import (
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type Tokens struct {
	Secret []byte
	TTL    time.Duration
}

func (t Tokens) Issue(userID uint64) (string, error) {
	now := time.Now().UTC()
	c := jwt.RegisteredClaims{Issuer: "gamelink", Audience: jwt.ClaimStrings{"gamelink"}, Subject: strconv.FormatUint(userID, 10), ID: uuid.NewString(), IssuedAt: jwt.NewNumericDate(now), NotBefore: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(t.TTL))}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(t.Secret)
}

func (t Tokens) Parse(raw string) (*jwt.RegisteredClaims, uint64, error) {
	c := &jwt.RegisteredClaims{}
	_, err := jwt.ParseWithClaims(raw, c, func(token *jwt.Token) (any, error) { return t.Secret, nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("gamelink"), jwt.WithAudience("gamelink"), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil {
		return nil, 0, err
	}
	id, err := strconv.ParseUint(c.Subject, 10, 64)
	if err != nil || id == 0 || c.ID == "" {
		return nil, 0, fmt.Errorf("invalid token subject or id")
	}
	return c, id, nil
}
