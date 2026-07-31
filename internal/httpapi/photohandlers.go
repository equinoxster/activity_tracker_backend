// internal/httpapi/photohandlers.go
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"training-calculator-backup/internal/store"
)

// PhotoStore is the slice of the store the photo handlers need; *store.PG satisfies it.
type PhotoStore interface {
	CreatePhoto(ctx context.Context, userID, takenAt int64, filePath string, sizeBytes int64) (store.Photo, error)
	ListPhotos(ctx context.Context, userID int64) ([]store.Photo, error)
	GetPhoto(ctx context.Context, userID, id int64) (*store.Photo, error)
	DeletePhoto(ctx context.Context, userID, id int64) (*store.Photo, error)
}

const (
	maxPhotoBytes  = 10 << 20 // 10 MiB image cap
	photoFormSlack = 1 << 20  // multipart framing overhead allowance
)

// PostPhoto accepts a multipart upload: "taken_at" (epoch ms) + "file" (JPEG).
func (h *Handlers) PostPhoto(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPhotoBytes+photoFormSlack)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "photo too large (max 10 MB)")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid multipart body")
		return
	}
	takenAt, err := strconv.ParseInt(r.FormValue("taken_at"), 10, 64)
	if err != nil || takenAt <= 0 {
		writeJSONError(w, http.StatusBadRequest, "taken_at (epoch millis) is required")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "file part is required")
		return
	}
	defer file.Close()

	head := make([]byte, 512)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		writeJSONError(w, http.StatusBadRequest, "unreadable file")
		return
	}
	head = head[:n]
	if http.DetectContentType(head) != "image/jpeg" {
		writeJSONError(w, http.StatusUnsupportedMediaType, "only JPEG photos are accepted")
		return
	}

	userID := UserFrom(r).ID
	userDir := filepath.Join(h.photosDir, strconv.FormatInt(userID, 10))
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		slog.Error("photo upload: create user dir", "dir", userDir, "err", err)
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	randBytes := make([]byte, 8)
	_, _ = rand.Read(randBytes)
	name := fmt.Sprintf("%d_%s.jpg", takenAt, hex.EncodeToString(randBytes))
	fullPath := filepath.Join(userDir, name)

	out, err := os.Create(fullPath)
	if err != nil {
		slog.Error("photo upload: create file", "path", fullPath, "err", err)
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	size := int64(0)
	if n > 0 {
		wrote, err := out.Write(head)
		if err != nil {
			out.Close()
			_ = os.Remove(fullPath)
			slog.Error("photo upload: write header", "path", fullPath, "err", err)
			writeJSONError(w, http.StatusInternalServerError, "internal error")
			return
		}
		size += int64(wrote)
	}
	copied, err := io.Copy(out, file)
	closeErr := out.Close()
	size += copied
	if err != nil || closeErr != nil || size > maxPhotoBytes {
		_ = os.Remove(fullPath)
		if size > maxPhotoBytes {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "photo too large (max 10 MB)")
			return
		}
		slog.Error("photo upload: stream body", "path", fullPath, "copyErr", err, "closeErr", closeErr)
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}

	relPath := filepath.Join(strconv.FormatInt(userID, 10), name)
	p, err := h.photos.CreatePhoto(r.Context(), userID, takenAt, relPath, size)
	if err != nil {
		_ = os.Remove(fullPath)
		slog.Error("photo upload: insert row", "err", err)
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *Handlers) ListPhotos(w http.ResponseWriter, r *http.Request) {
	photos, err := h.photos.ListPhotos(r.Context(), UserFrom(r).ID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, photos)
}

// GetPhoto serves the image bytes; 404 covers both "missing" and "not yours".
func (h *Handlers) GetPhoto(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid photo id")
		return
	}
	p, err := h.photos.GetPhoto(r.Context(), UserFrom(r).ID, id)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if p == nil {
		writeJSONError(w, http.StatusNotFound, "no such photo")
		return
	}
	// Only ever serve paths inside photosDir.
	rel := filepath.Clean("/" + p.FilePath)
	http.ServeFile(w, r, filepath.Join(h.photosDir, rel))
}

func (h *Handlers) DeletePhoto(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid photo id")
		return
	}
	p, err := h.photos.DeletePhoto(r.Context(), UserFrom(r).ID, id)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if p == nil {
		writeJSONError(w, http.StatusNotFound, "no such photo")
		return
	}
	rel := filepath.Clean("/" + p.FilePath)
	_ = os.Remove(filepath.Join(h.photosDir, rel))
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
