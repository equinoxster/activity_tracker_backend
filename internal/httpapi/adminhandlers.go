// internal/httpapi/adminhandlers.go
package httpapi

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"training-calculator-backup/internal/auth"
	"training-calculator-backup/internal/store"
)

func validRole(role string) bool { return role == "admin" || role == "user" }

func (h *Handlers) AdminListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.users.ListUsers(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, users)
}

type adminCreateUserRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

func (h *Handlers) AdminCreateUser(w http.ResponseWriter, r *http.Request) {
	var req adminCreateUserRequest
	if tooLarge, err := decodeJSON(w, r, h.maxBody, &req); err != nil {
		if tooLarge {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request too large")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Username == "" || req.Password == "" || !validRole(req.Role) {
		writeJSONError(w, http.StatusBadRequest, "username, password, and role (admin|user) are required")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	u, err := h.users.CreateUser(r.Context(), req.Username, hash, req.Role)
	if errors.Is(err, store.ErrUsernameTaken) {
		writeJSONError(w, http.StatusConflict, "username already taken")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, u)
}

type adminPatchUserRequest struct {
	Password *string `json:"password"`
	Role     *string `json:"role"`
	Disabled *bool   `json:"disabled"`
}

func (h *Handlers) AdminPatchUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	var req adminPatchUserRequest
	if tooLarge, err := decodeJSON(w, r, h.maxBody, &req); err != nil {
		if tooLarge {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request too large")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Role != nil && !validRole(*req.Role) {
		writeJSONError(w, http.StatusBadRequest, "role must be admin or user")
		return
	}
	// Demoting/disabling yourself as the last admin would lock everyone out.
	caller := UserFrom(r)
	if id == caller.ID {
		demote := req.Role != nil && *req.Role != "admin"
		disable := req.Disabled != nil && *req.Disabled
		if demote || disable {
			admins, err := h.users.CountAdmins(r.Context())
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, "internal error")
				return
			}
			if admins <= 1 {
				writeJSONError(w, http.StatusBadRequest, "cannot demote or disable the last admin")
				return
			}
		}
	}
	var hash *string
	if req.Password != nil {
		if *req.Password == "" {
			writeJSONError(w, http.StatusBadRequest, "password must not be empty")
			return
		}
		hashed, err := auth.HashPassword(*req.Password)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "internal error")
			return
		}
		hash = &hashed
	}
	if err := h.users.UpdateUser(r.Context(), id, hash, req.Role, req.Disabled); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// AdminGetUserData returns the target user's full dataset, read-only: there is
// deliberately no admin write path for another user's data.
func (h *Handlers) AdminGetUserData(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	u, err := h.users.GetUserByID(r.Context(), id)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if u == nil {
		writeJSONError(w, http.StatusNotFound, "no such user")
		return
	}
	ds, err := h.store.LoadDataset(r.Context(), id)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, ds)
}

func (h *Handlers) AdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	if id == UserFrom(r).ID {
		writeJSONError(w, http.StatusBadRequest, "cannot delete your own account")
		return
	}
	if err := h.users.DeleteUser(r.Context(), id); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	// Photo rows cascade with the user; the files need explicit cleanup.
	if h.photosDir != "" {
		_ = os.RemoveAll(filepath.Join(h.photosDir, strconv.FormatInt(id, 10)))
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
