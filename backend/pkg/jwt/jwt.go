package jwt

import (
	"errors"
	"fmt"
	"strings"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"
)

var (
	ErrInvalid = errors.New("jwt: invalid token")
	ErrExpired = errors.New("jwt: expired token")
)

type HS256 struct {
	key      []byte
	issuer   string
	audience string
}

func NewHS256(key []byte, issuer, audience string) (*HS256, error) {
	if len(key) < 32 || strings.TrimSpace(issuer) == "" || strings.TrimSpace(audience) == "" {
		return nil, fmt.Errorf("jwt: expected a key of at least 32 bytes and nonempty issuer and audience")
	}
	return &HS256{key: append([]byte(nil), key...), issuer: issuer, audience: audience}, nil
}

func (h *HS256) Sign(claims jwtlib.Claims) (string, error) {
	return jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, claims).SignedString(h.key)
}

func (h *HS256) Verify(raw string, claims jwtlib.Claims, now time.Time) error {
	token, err := jwtlib.ParseWithClaims(raw, claims, func(t *jwtlib.Token) (any, error) {
		if t.Method != jwtlib.SigningMethodHS256 {
			return nil, ErrInvalid
		}
		return h.key, nil
	}, jwtlib.WithValidMethods([]string{"HS256"}), jwtlib.WithIssuer(h.issuer),
		jwtlib.WithAudience(h.audience), jwtlib.WithExpirationRequired(), jwtlib.WithIssuedAt(),
		jwtlib.WithTimeFunc(func() time.Time { return now }), jwtlib.WithStrictDecoding())
	if err != nil && !errors.Is(err, jwtlib.ErrTokenInvalidClaims) {
		return ErrInvalid
	}
	issued, issuedErr := claims.GetIssuedAt()
	expiry, expiryErr := claims.GetExpirationTime()
	if issuedErr != nil || expiryErr != nil || issued == nil || expiry == nil || !expiry.After(issued.Time) {
		return ErrInvalid
	}
	if err != nil {
		if expiredOnly(err) {
			return ErrExpired
		}
		return ErrInvalid
	}
	if token == nil || !token.Valid {
		return ErrInvalid
	}
	return nil
}

func expiredOnly(err error) bool {
	if !errors.Is(err, jwtlib.ErrTokenExpired) {
		return false
	}
	return onlyExpirationErrors(err)
}

func onlyExpirationErrors(err error) bool {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, cause := range joined.Unwrap() {
			if !onlyExpirationErrors(cause) {
				return false
			}
		}
		return true
	}
	if cause := errors.Unwrap(err); cause != nil {
		return onlyExpirationErrors(cause)
	}
	return err == jwtlib.ErrTokenInvalidClaims || err == jwtlib.ErrTokenExpired
}
