// internal/store/photos.go
package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Photo is one progression-photo metadata row; the bytes live on disk under
// PHOTOS_DIR at FilePath (relative, "<user_id>/<name>.jpg").
type Photo struct {
	ID        int64  `json:"id"`
	TakenAt   int64  `json:"taken_at"`
	SizeBytes int64  `json:"size_bytes"`
	FilePath  string `json:"-"`
}

func (s *PG) CreatePhoto(ctx context.Context, userID, takenAt int64, filePath string, sizeBytes int64) (Photo, error) {
	var p Photo
	p.TakenAt = takenAt
	p.FilePath = filePath
	p.SizeBytes = sizeBytes
	err := s.pool.QueryRow(ctx,
		`INSERT INTO photos (user_id, taken_at, file_path, size_bytes)
		 VALUES ($1, $2, $3, $4) RETURNING id`,
		userID, takenAt, filePath, sizeBytes,
	).Scan(&p.ID)
	return p, err
}

func (s *PG) ListPhotos(ctx context.Context, userID int64) ([]Photo, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, taken_at, file_path, size_bytes FROM photos
		 WHERE user_id = $1 ORDER BY taken_at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	photos := []Photo{}
	for rows.Next() {
		var p Photo
		if err := rows.Scan(&p.ID, &p.TakenAt, &p.FilePath, &p.SizeBytes); err != nil {
			return nil, err
		}
		photos = append(photos, p)
	}
	return photos, rows.Err()
}

// GetPhoto returns nil when the photo does not exist or belongs to another user.
func (s *PG) GetPhoto(ctx context.Context, userID, id int64) (*Photo, error) {
	var p Photo
	err := s.pool.QueryRow(ctx,
		`SELECT id, taken_at, file_path, size_bytes FROM photos
		 WHERE user_id = $1 AND id = $2`, userID, id,
	).Scan(&p.ID, &p.TakenAt, &p.FilePath, &p.SizeBytes)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// DeletePhoto removes the row and returns it (for file cleanup); nil when absent.
func (s *PG) DeletePhoto(ctx context.Context, userID, id int64) (*Photo, error) {
	var p Photo
	err := s.pool.QueryRow(ctx,
		`DELETE FROM photos WHERE user_id = $1 AND id = $2
		 RETURNING id, taken_at, file_path, size_bytes`, userID, id,
	).Scan(&p.ID, &p.TakenAt, &p.FilePath, &p.SizeBytes)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}
