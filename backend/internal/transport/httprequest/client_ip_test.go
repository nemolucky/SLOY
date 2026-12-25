package httprequest

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestTrustedClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("2001:db8:1::/48")}
	for _, tc := range []struct {
		name, peer string
		headers    []string
		want       string
	}{
		{"direct", "198.51.100.1:80", nil, "198.51.100.1"},
		{"direct spoof", "198.51.100.1:80", []string{"203.0.113.1"}, "198.51.100.1"},
		{"proxy", "192.0.2.1:80", []string{"198.51.100.2"}, "198.51.100.2"},
		{"chain", "[2001:db8:1::1]:80", []string{"2001:db8:2::1, 192.0.2.2", "2001:db8:1::2"}, "2001:db8:2::1"},
		{"untrusted intermediate", "192.0.2.1:80", []string{"malformed, 203.0.113.1, 198.51.100.2, 192.0.2.2"}, "198.51.100.2"},
		{"malformed suffix", "192.0.2.1:80", []string{"198.51.100.2, invalid, 192.0.2.2"}, "192.0.2.1"},
		{"empty hop", "192.0.2.1:80", []string{"198.51.100.2,"}, "192.0.2.1"},
		{"no header, ignores X-Real-IP", "192.0.2.1:80", nil, "192.0.2.1"},
		{"all trusted", "192.0.2.1:80", []string{"192.0.2.2, 2001:db8:1::2"}, "192.0.2.1"},
		{"mapped", "[::ffff:192.0.2.1]:80", []string{"::ffff:198.51.100.2"}, "198.51.100.2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.peer
			req.Header["X-Forwarded-For"] = tc.headers
			req.Header.Set("X-Real-IP", "203.0.113.7")
			handler := TrustedClientIP(trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got, err := ClientIP(r)
				if err != nil || got.String() != tc.want {
					t.Fatalf("ClientIP = %s, %v, want %s", got, err, tc.want)
				}
			}))
			handler.ServeHTTP(httptest.NewRecorder(), req)
		})
	}
}
