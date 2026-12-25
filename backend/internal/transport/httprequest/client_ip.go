package httprequest

import (
	"context"
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

type clientIPKey struct{}

// ClientIP returns the resolved address or, without the middleware, the direct peer.
func ClientIP(r *http.Request) (netip.Addr, error) {
	if addr, ok := r.Context().Value(clientIPKey{}).(netip.Addr); ok {
		return addr, nil
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, err
	}
	return peer.Addr().Unmap().WithZone(""), nil
}

// TrustedClientIP resolves the client address at the configured proxy boundary.
func TrustedClientIP(trusted []netip.Prefix) func(http.Handler) http.Handler {
	trusted = slices.Clone(trusted)
	isTrusted := func(addr netip.Addr) bool {
		return slices.ContainsFunc(trusted, func(prefix netip.Prefix) bool { return prefix.Contains(addr) })
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			peer, err := ClientIP(r)
			if err == nil && isTrusted(peer) {
				addr := forwardedClientIP(r.Header.Values("X-Forwarded-For"), peer, isTrusted)
				r = r.WithContext(context.WithValue(r.Context(), clientIPKey{}, addr))
			}
			next.ServeHTTP(w, r)
		})
	}
}

func forwardedClientIP(values []string, peer netip.Addr, isTrusted func(netip.Addr) bool) netip.Addr {
	for i := len(values) - 1; i >= 0; i-- {
		hops := strings.Split(values[i], ",")
		for j := len(hops) - 1; j >= 0; j-- {
			addr, err := netip.ParseAddr(strings.TrimSpace(hops[j]))
			if err != nil || addr.Zone() != "" {
				return peer
			}
			addr = addr.Unmap()
			if !isTrusted(addr) {
				return addr
			}
		}
	}
	return peer
}
