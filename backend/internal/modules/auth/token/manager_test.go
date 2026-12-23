package token

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
)

func TestIssueTokenPair(t *testing.T) {
	m, _ := fixture(t)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	account, session := uuid.New(), uuid.New()
	var previous uuid.UUID
	for range 2 {
		pair, err := m.IssueTokenPair(account, session, accounts.RoleAdmin, now)
		if err != nil {
			t.Fatal(err)
		}
		access, err := m.ValidateAccessToken(pair.AccessToken, now)
		if err != nil {
			t.Fatal(err)
		}
		refresh, err := m.ValidateRefreshToken(pair.RefreshToken, now)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []*domain.TokenClaims{access, refresh} {
			if c.AccountID != account || c.SessionID != session || !c.IssuedAt.Equal(now) {
				t.Fatal("identity or issuance time changed")
			}
		}
		if access.Type != domain.TokenTypeAccess || access.Role == nil || *access.Role != accounts.RoleAdmin ||
			!access.ExpiresAt.Equal(now.Add(15*time.Minute)) || refresh.Role != nil || refresh.Type != domain.TokenTypeRefresh ||
			!refresh.ExpiresAt.Equal(now.Add(720*time.Hour)) || refresh.TokenID == nil || *refresh.TokenID == previous {
			t.Fatal("incorrect claims or repeated refresh jti")
		}
		previous = *refresh.TokenID
		_, err = m.ValidateRefreshToken(pair.AccessToken, now)
		requireTokenError(t, err, domain.ErrInvalidToken)
		_, err = m.ValidateAccessToken(pair.RefreshToken, now)
		requireTokenError(t, err, domain.ErrInvalidToken)
	}
}

func fixture(t *testing.T) (*Manager, []byte) {
	t.Helper()
	key := bytes.Repeat([]byte{1}, 32)
	m, err := NewManager(base64.StdEncoding.EncodeToString(key),
		base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32)), "issuer", "audience", 15*time.Minute, 720*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return m, key
}

func requireTokenError(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

func TestValidateToken(t *testing.T) {
	m, key := fixture(t)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		change func(jwtlib.MapClaims)
		method jwtlib.SigningMethod
		key    any
		want   error
	}{
		{name: "valid"},
		{name: "expired at boundary", change: func(c jwtlib.MapClaims) { c["exp"] = now.Unix() }, want: domain.ErrTokenExpired},
		{name: "expires next second", change: func(c jwtlib.MapClaims) { c["exp"] = now.Unix() + 1 }},
		{name: "missing exp", change: func(c jwtlib.MapClaims) { delete(c, "exp") }, want: domain.ErrInvalidToken},
		{name: "invalid exp", change: func(c jwtlib.MapClaims) { c["exp"] = "tomorrow" }, want: domain.ErrInvalidToken},
		{name: "missing iat", change: func(c jwtlib.MapClaims) { delete(c, "iat") }, want: domain.ErrInvalidToken},
		{name: "future iat", change: func(c jwtlib.MapClaims) { c["iat"] = now.Unix() + 1 }, want: domain.ErrInvalidToken},
		{name: "fractional future iat", change: func(c jwtlib.MapClaims) { c["iat"] = float64(now.Unix()) + 0.5 }, want: domain.ErrInvalidToken},

		{name: "future nbf", change: func(c jwtlib.MapClaims) { c["nbf"] = now.Unix() + 1 }, want: domain.ErrInvalidToken},
		{name: "wrong issuer", change: func(c jwtlib.MapClaims) { c["iss"] = "other" }, want: domain.ErrInvalidToken},
		{name: "wrong audience", change: func(c jwtlib.MapClaims) { c["aud"] = "other" }, want: domain.ErrInvalidToken},
		{name: "expired and wrong audience", change: func(c jwtlib.MapClaims) { c["exp"] = now.Unix(); c["aud"] = "other" }, want: domain.ErrInvalidToken},
		{name: "missing subject", change: func(c jwtlib.MapClaims) { delete(c, "sub") }, want: domain.ErrInvalidToken},
		{name: "invalid subject", change: func(c jwtlib.MapClaims) { c["sub"] = "invalid" }, want: domain.ErrInvalidToken},
		{name: "missing session", change: func(c jwtlib.MapClaims) { delete(c, "sid") }, want: domain.ErrInvalidToken},
		{name: "nil session", change: func(c jwtlib.MapClaims) { c["sid"] = uuid.Nil.String() }, want: domain.ErrInvalidToken},
		{name: "missing role", change: func(c jwtlib.MapClaims) { delete(c, "role") }, want: domain.ErrInvalidToken},
		{name: "invalid role", change: func(c jwtlib.MapClaims) { c["role"] = "owner" }, want: domain.ErrInvalidToken},
		{name: "wrong type", change: func(c jwtlib.MapClaims) { c["type"] = "refresh" }, want: domain.ErrInvalidTokenType},
		{name: "wrong secret", key: bytes.Repeat([]byte{3}, 32), want: domain.ErrInvalidToken},
		{name: "none", method: jwtlib.SigningMethodNone, key: jwtlib.UnsafeAllowNoneSignatureType, want: domain.ErrInvalidToken},
		{name: "HS384", method: jwtlib.SigningMethodHS384, want: domain.ErrInvalidToken},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := jwtlib.MapClaims{"sub": uuid.NewString(), "sid": uuid.NewString(), "type": "access", "role": "customer",
				"iss": "issuer", "aud": "audience", "iat": now.Unix() - 60, "exp": now.Unix() + 60}
			if tc.change != nil {
				tc.change(c)
			}
			method, signingKey := tc.method, tc.key
			if method == nil {
				method = jwtlib.SigningMethodHS256
			}
			if signingKey == nil {
				signingKey = key
			}
			raw, err := jwtlib.NewWithClaims(method, c).SignedString(signingKey)
			if err != nil {
				t.Fatal(err)
			}
			_, err = m.ValidateAccessToken(domain.Secret(raw), now)
			requireTokenError(t, err, tc.want)
		})
	}
	t.Run("damaged signature", func(t *testing.T) {
		pair, err := m.IssueTokenPair(uuid.New(), uuid.New(), accounts.RoleCustomer, now)
		if err != nil {
			t.Fatal(err)
		}
		_, err = m.ValidateAccessToken(pair.AccessToken+"A", now)
		requireTokenError(t, err, domain.ErrInvalidToken)
	})
}

func TestRefreshRequiredClaims(t *testing.T) {
	m, _ := fixture(t)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		jti  string
		role bool
		want error
	}{
		{"valid", uuid.NewString(), false, nil},
		{"missing jti", "", false, domain.ErrInvalidToken},
		{"invalid jti", "invalid", false, domain.ErrInvalidToken},
		{"refresh with role", uuid.NewString(), true, domain.ErrInvalidToken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := jwtlib.MapClaims{"sub": uuid.NewString(), "sid": uuid.NewString(), "type": "refresh",
				"iss": "issuer", "aud": "audience", "iat": now.Unix(), "exp": now.Unix() + 60}
			if tc.jti != "" {
				c["jti"] = tc.jti
			}
			if tc.role {
				c["role"] = "customer"
			}
			raw, err := m.refresh.Sign(c)
			if err != nil {
				t.Fatal(err)
			}
			_, err = m.ValidateRefreshToken(domain.Secret(raw), now)
			requireTokenError(t, err, tc.want)
		})
	}
}

func TestHashRefreshToken(t *testing.T) {
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if HashRefreshToken("abc") != want || HashRefreshToken("abcd") == want {
		t.Fatal("expected SHA-256 hex of the complete input")
	}
}
