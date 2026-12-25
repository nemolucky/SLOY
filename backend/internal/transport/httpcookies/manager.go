package httpcookies

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	AccessCookieName  = "access_token"
	RefreshCookieName = "refresh_token"
	accessPath        = "/api/v1"
	refreshPath       = "/api/v1/auth"
)

var (
	ErrAmbiguousCookie = errors.New("auth cookies: duplicate cookie")
	ErrInvalidToken    = errors.New("auth cookies: invalid token value or lifetime")
)

type Tokens struct {
	AccessToken      string
	AccessExpiresAt  time.Time
	RefreshToken     string
	RefreshExpiresAt time.Time
}

type Manager struct {
	secure   bool
	sameSite http.SameSite
}

func New(secure bool, sameSite string) (*Manager, error) {
	var mode http.SameSite
	switch sameSite {
	case "lax":
		mode = http.SameSiteLaxMode
	case "strict":
		mode = http.SameSiteStrictMode
	case "none":
		if !secure {
			return nil, errors.New("auth cookies: SameSite=None requires Secure")
		}
		mode = http.SameSiteNoneMode
	default:
		return nil, errors.New("auth cookies: invalid SameSite")
	}
	return &Manager{secure: secure, sameSite: mode}, nil
}

// SetTokens expects the expiration times of the already issued JWTs.
func (m *Manager) SetTokens(w http.ResponseWriter, tokens Tokens) error {
	now := time.Now()
	access, err := m.tokenCookie(AccessCookieName, accessPath, tokens.AccessToken, tokens.AccessExpiresAt, now)
	if err != nil {
		return err
	}
	refresh, err := m.tokenCookie(RefreshCookieName, refreshPath, tokens.RefreshToken, tokens.RefreshExpiresAt, now)
	if err != nil {
		return err
	}
	http.SetCookie(w, access)
	http.SetCookie(w, refresh)
	return nil
}

func (m *Manager) ClearTokens(w http.ResponseWriter) {
	for _, cookie := range []*http.Cookie{m.cookie(AccessCookieName, accessPath), m.cookie(RefreshCookieName, refreshPath)} {
		cookie.MaxAge = -1
		cookie.Expires = time.Unix(0, 0).UTC()
		http.SetCookie(w, cookie)
	}
}

func (m *Manager) AccessToken(r *http.Request) (string, error) {
	return readToken(r, AccessCookieName)
}

func (m *Manager) RefreshToken(r *http.Request) (string, error) {
	return readToken(r, RefreshCookieName)
}

func readToken(r *http.Request, name string) (string, error) {
	var raw string
	for _, header := range r.Header.Values("Cookie") {
		for part := range strings.SplitSeq(header, ";") {
			part = strings.TrimSpace(part)
			key, _, hasValue := strings.Cut(part, "=")
			if !hasValue || strings.TrimSpace(key) != name {
				continue
			}
			// Count duplicates before parsing values, including malformed ones.
			if raw != "" {
				return "", fmt.Errorf("%w: %s", ErrAmbiguousCookie, name)
			}
			raw = part
		}
	}
	if raw == "" {
		return "", nil
	}
	cookies, err := http.ParseCookie(raw)
	if err != nil {
		return "", nil
	}
	return cookies[0].Value, nil
}

func (m *Manager) tokenCookie(name, path, value string, expiry, now time.Time) (*http.Cookie, error) {
	cookie := m.cookie(name, path)
	cookie.Value = value
	cookie.Expires = expiry.UTC().Truncate(time.Second)
	// Max-Age uses whole seconds. A zero value would create a session cookie.
	cookie.MaxAge = int(cookie.Expires.Sub(now) / time.Second)
	if value == "" || cookie.MaxAge <= 0 || cookie.Valid() != nil {
		return nil, fmt.Errorf("%w: %s", ErrInvalidToken, name)
	}
	return cookie, nil
}

func (m *Manager) cookie(name, path string) *http.Cookie {
	return &http.Cookie{Name: name, Path: path, HttpOnly: true, Secure: m.secure, SameSite: m.sameSite}
}
