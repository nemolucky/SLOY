package cookies_test

import (
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	httpcookies "github.com/nemolucky/SLOY/backend/internal/transport/http/cookies"
)

func newManager(t *testing.T, secure bool, sameSite string) *httpcookies.Manager {
	t.Helper()
	manager, err := httpcookies.New(secure, sameSite)
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func TestSetAndClearTokens(t *testing.T) {
	manager := newManager(t, true, "strict")
	now := time.Now()
	tokens := httpcookies.Tokens{
		AccessToken: "access-jwt", AccessExpiresAt: now.Add(15*time.Minute + 300*time.Millisecond),
		RefreshToken: "refresh-jwt", RefreshExpiresAt: now.Add(30 * 24 * time.Hour),
	}
	w := httptest.NewRecorder()
	before := time.Now()
	if err := manager.SetTokens(w, tokens); err != nil {
		t.Fatal(err)
	}
	after := time.Now()
	issued := w.Result().Cookies()
	if len(issued) != 2 {
		t.Fatalf("expected only the two JWT cookies, got %d cookies", len(issued))
	}
	for i, want := range []struct {
		name, path, value string
		expiry            time.Time
	}{
		{httpcookies.AccessCookieName, "/api/v1", tokens.AccessToken, tokens.AccessExpiresAt},
		{httpcookies.RefreshCookieName, "/api/v1/auth", tokens.RefreshToken, tokens.RefreshExpiresAt},
	} {
		cookie := issued[i]
		expires := want.expiry.Truncate(time.Second)
		if cookie.Name != want.name || cookie.Path != want.path || cookie.Value != want.value ||
			!cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Domain != "" ||
			!cookie.Expires.Equal(expires) {
			t.Fatalf("wrong attributes for %s", want.name)
		}
		if cookie.MaxAge <= 0 || time.Duration(cookie.MaxAge)*time.Second > expires.Sub(before) ||
			cookie.MaxAge < int(expires.Sub(after)/time.Second) {
			t.Fatalf("wrong Max-Age for %s", want.name)
		}
	}

	w = httptest.NewRecorder()
	manager.ClearTokens(w)
	cleared := w.Result().Cookies()
	if len(cleared) != 2 {
		t.Fatal("expected exactly two deletion cookies")
	}
	for i, cookie := range cleared {
		before := issued[i]
		if cookie.Name != before.Name || cookie.Path != before.Path || cookie.Domain != before.Domain ||
			cookie.SameSite != before.SameSite || cookie.HttpOnly != before.HttpOnly || cookie.Secure != before.Secure ||
			cookie.Value != "" || cookie.MaxAge != -1 || cookie.Expires.IsZero() || !cookie.Expires.Before(now) {
			t.Fatalf("wrong deletion attributes for %s", before.Name)
		}
	}
}

func TestCookieJarPaths(t *testing.T) {
	manager := newManager(t, true, "lax")
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	parse := func(raw string) *url.URL {
		t.Helper()
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	auth := parse("https://api.example.test/api/v1/auth/verify")
	accounts := parse("https://api.example.test/api/v1/accounts/me")
	w := httptest.NewRecorder()
	exp := time.Now().Add(time.Hour)
	if err := manager.SetTokens(w, httpcookies.Tokens{AccessToken: "access", AccessExpiresAt: exp, RefreshToken: "refresh", RefreshExpiresAt: exp}); err != nil {
		t.Fatal(err)
	}
	jar.SetCookies(auth, w.Result().Cookies())
	for _, tc := range []struct {
		url             string
		access, refresh string
	}{
		{auth.String(), "access", "refresh"},
		{accounts.String(), "access", ""},
		{"https://api.example.test/api/v1/authentication", "access", ""},
		{"https://api.example.test/", "", ""},
		{"https://api.example.test/api/v10/auth", "", ""},
		{"https://other.example.test/api/v1/auth", "", ""},
		{"http://api.example.test/api/v1/auth", "", ""},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.url, nil)
		for _, cookie := range jar.Cookies(req.URL) {
			req.AddCookie(cookie)
		}
		access, accessErr := manager.AccessToken(req)
		refresh, refreshErr := manager.RefreshToken(req)
		if accessErr != nil || refreshErr != nil || access != tc.access || refresh != tc.refresh {
			t.Fatalf("unexpected cookie scope at %s", tc.url)
		}
	}
	w = httptest.NewRecorder()
	manager.ClearTokens(w)
	jar.SetCookies(accounts, w.Result().Cookies())
	if len(jar.Cookies(auth)) != 0 || len(jar.Cookies(accounts)) != 0 {
		t.Fatal("deletion from Accounts did not clear both cookie paths")
	}
}

func TestReadTokens(t *testing.T) {
	m := newManager(t, false, "lax")
	for _, tc := range []struct {
		name                  string
		headers               []string
		access, refresh       string
		accessErr, refreshErr error
	}{
		{name: "both absent"},
		{name: "values", headers: []string{"access_token=access; refresh_token=refresh"}, access: "access", refresh: "refresh"},
		{name: "empty", headers: []string{"access_token=; refresh_token="}},
		{name: "duplicate access", headers: []string{"access_token=; access_token=access"}, accessErr: httpcookies.ErrAmbiguousCookie},
		{name: "duplicate with malformed value", headers: []string{`access_token="broken; access_token=access`}, accessErr: httpcookies.ErrAmbiguousCookie},
		{name: "duplicate refresh across headers", headers: []string{"refresh_token=one", "refresh_token=two"}, refreshErr: httpcookies.ErrAmbiguousCookie},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth?access_token=query&refresh_token=query", strings.NewReader("access_token=body&refresh_token=body"))
			req.Header.Set("Authorization", "Bearer fixture")
			for _, h := range tc.headers {
				req.Header.Add("Cookie", h)
			}
			access, accessErr := m.AccessToken(req)
			refresh, refreshErr := m.RefreshToken(req)
			if access != tc.access || refresh != tc.refresh || !errors.Is(accessErr, tc.accessErr) || !errors.Is(refreshErr, tc.refreshErr) {
				t.Fatal("incorrect token extraction")
			}
		})
	}
}

func TestSetTokensRejectsUnusablePair(t *testing.T) {
	m := newManager(t, false, "lax")
	for _, tc := range []struct {
		value string
		ttl   time.Duration
	}{
		{"", time.Hour},
		{"bad;cookie", time.Hour},
		{"refresh", -time.Second},
		{"refresh", 500 * time.Millisecond},
	} {
		now := time.Now()
		w := httptest.NewRecorder()
		err := m.SetTokens(w, httpcookies.Tokens{
			AccessToken: "access", AccessExpiresAt: now.Add(time.Hour), RefreshToken: tc.value, RefreshExpiresAt: now.Add(tc.ttl),
		})
		if !errors.Is(err, httpcookies.ErrInvalidToken) || len(w.Header().Values("Set-Cookie")) != 0 {
			t.Fatal("invalid token pair produced a partial response")
		}
	}
}

func TestCookieConfig(t *testing.T) {
	for _, tc := range []struct {
		secure bool
		mode   string
		want   http.SameSite
	}{
		{false, "lax", http.SameSiteLaxMode},
		{true, "none", http.SameSiteNoneMode},
		{false, "none", 0},
		{true, "invalid", 0},
	} {
		m, err := httpcookies.New(tc.secure, tc.mode)
		if tc.want == 0 {
			if err == nil {
				t.Fatal("unsafe or unknown SameSite accepted")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		m.ClearTokens(w)
		for _, c := range w.Result().Cookies() {
			if c.SameSite != tc.want || c.Secure != tc.secure {
				t.Fatal("configured cookie attributes were not used")
			}
		}
	}
}
