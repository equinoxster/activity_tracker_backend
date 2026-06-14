// internal/httpapi/auth.go
package httpapi

import (
	"crypto/subtle"
	"net/http"
)

// APIKeyAuth rejects any request whose X-Api-Key header does not match key.
func APIKeyAuth(key string, next http.Handler) http.Handler {
	want := []byte(key)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := []byte(r.Header.Get("X-Api-Key"))
		if subtle.ConstantTimeCompare(got, want) != 1 {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next.ServeHTTP(w, r)
	})
}
