// internal/httpapi/auth.go
package httpapi

import (
	"context"
	"net/http"
	"strings"

	"training-calculator-backup/internal/auth"
	"training-calculator-backup/internal/store"
)

type ctxKey int

const userKey ctxKey = 0

// AuthedUser is the resolved identity injected into the request context.
type AuthedUser struct {
	ID       int64
	Username string
	Role     string
}

// UserStore is the slice of the store the auth layer needs; *store.PG satisfies it.
type UserStore interface {
	ResolveToken(ctx context.Context, tokenHash string) (*store.User, error)
	DeleteToken(ctx context.Context, tokenHash string) error
	GetUserByUsername(ctx context.Context, username string) (*store.User, string, error)
	GetUserByID(ctx context.Context, id int64) (*store.User, error)
	CreateToken(ctx context.Context, tokenHash string, userID int64) error
	CreateUser(ctx context.Context, username, passwordHash, role string) (store.User, error)
	ListUsers(ctx context.Context) ([]store.User, error)
	UpdateUser(ctx context.Context, id int64, passwordHash *string, role *string, disabled *bool) error
	DeleteUser(ctx context.Context, id int64) error
	CountAdmins(ctx context.Context) (int, error)
	RecordLoginAttempt(ctx context.Context, ip, username string, success bool) error
	ListLoginAttempts(ctx context.Context, limit int) ([]store.LoginAttempt, error)
}

// BearerAuth resolves "Authorization: Bearer <token>" to a user and stores it
// in the request context; 401 otherwise.
func BearerAuth(users UserStore, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(r)
		if !ok {
			writeJSONError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		u, err := users.ResolveToken(r.Context(), auth.HashToken(token))
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "internal error")
			return
		}
		if u == nil {
			writeJSONError(w, http.StatusUnauthorized, "invalid or revoked token")
			return
		}
		authed := AuthedUser{ID: u.ID, Username: u.Username, Role: u.Role}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, authed)))
	})
}

func bearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(h, prefix) {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(h, prefix))
	return token, token != ""
}

// UserFrom returns the authenticated user; zero value outside BearerAuth.
func UserFrom(r *http.Request) AuthedUser {
	u, _ := r.Context().Value(userKey).(AuthedUser)
	return u
}

// RequireAdmin gates a handler on the admin role (must run inside BearerAuth).
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if UserFrom(r).Role != "admin" {
			writeJSONError(w, http.StatusForbidden, "admin role required")
			return
		}
		next.ServeHTTP(w, r)
	})
}
