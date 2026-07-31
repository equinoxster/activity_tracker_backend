// internal/httpapi/clientip.go
package httpapi

import (
	"net"
	"net/http"
	"strings"
)

// clientIP resolves the caller's IP for rate limiting. Only honour
// X-Forwarded-For when the deployment says a trusted proxy sets it.
func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			if first, _, ok := strings.Cut(xff, ","); ok {
				return strings.TrimSpace(first)
			}
			return strings.TrimSpace(xff)
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}
