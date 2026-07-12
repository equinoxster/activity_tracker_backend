// internal/httpapi/authhandlers.go
package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"training-calculator-backup/internal/auth"
)

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (h *Handlers) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if tooLarge, err := decodeJSON(w, r, h.maxBody, &req); err != nil {
		if tooLarge {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request too large")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	ip := clientIP(r, h.trustProxy)
	recordAttempt := func(success bool) {
		if err := h.users.RecordLoginAttempt(r.Context(), ip, req.Username, success); err != nil {
			slog.Error("record login attempt", "err", err)
		}
	}
	// Brute-force gates run BEFORE any bcrypt work.
	if blocked, retry := h.guard.CheckIP(ip); blocked {
		recordAttempt(false)
		tooManyAttempts(w, retry)
		return
	}
	if locked, retry := h.guard.CheckAccount(req.Username); locked {
		recordAttempt(false)
		tooManyAttempts(w, retry)
		return
	}

	u, hash, err := h.users.GetUserByUsername(r.Context(), req.Username)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	// Same response for unknown user, disabled user, and wrong password.
	if u == nil || u.Disabled || hash == "" || !auth.CheckPassword(hash, req.Password) {
		h.guard.RecordFailure(ip, req.Username)
		recordAttempt(false)
		writeJSONError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	h.guard.RecordSuccess(req.Username)
	recordAttempt(true)
	token, tokenHash, err := auth.NewToken()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if err := h.users.CreateToken(r.Context(), tokenHash, u.ID); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"token":    token,
		"username": u.Username,
		"role":     u.Role,
	})
}

func (h *Handlers) Logout(w http.ResponseWriter, r *http.Request) {
	if token, ok := bearerToken(r); ok {
		if err := h.users.DeleteToken(r.Context(), auth.HashToken(token)); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handlers) Me(w http.ResponseWriter, r *http.Request) {
	u := UserFrom(r)
	writeJSON(w, http.StatusOK, map[string]string{
		"username": u.Username,
		"role":     u.Role,
	})
}

func tooManyAttempts(w http.ResponseWriter, retry time.Duration) {
	seconds := int(retry.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", fmt.Sprintf("%d", seconds))
	writeJSONError(w, http.StatusTooManyRequests, "too many attempts")
}

// AdminLoginAttempts returns the recent audit trail plus currently active blocks.
func (h *Handlers) AdminLoginAttempts(w http.ResponseWriter, r *http.Request) {
	attempts, err := h.users.ListLoginAttempts(r.Context(), 100)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	blockedIPs, lockedAccounts := h.guard.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"attempts":        attempts,
		"blocked_ips":     blockedIPs,
		"locked_accounts": lockedAccounts,
	})
}
