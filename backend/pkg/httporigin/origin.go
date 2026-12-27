// Package httporigin extracts and validates HTTP(S) origins for exact matching.
package httporigin

import (
	"net/url"
	"strconv"
	"strings"
)

// Parse returns scheme://host[:port]. A Referer may also have a path and query.
func Parse(value string, referer bool) (string, bool) {
	if strings.ContainsAny(value, "\\# \t\r\n") {
		return "", false
	}
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || strings.ContainsAny(u.Host, "*,") || u.User != nil ||
		(u.Scheme != "https" && u.Scheme != "http") {
		return "", false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", false
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return "", false
	}
	origin := u.Scheme + "://" + u.Host
	if !referer && value != origin {
		return "", false
	}
	return origin, true
}
