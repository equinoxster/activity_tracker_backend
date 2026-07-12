// internal/store/store.go
package store

import (
	"context"

	"training-calculator-backup/internal/model"
)

// Store is the persistence boundary consumed by the HTTP layer.
type Store interface {
	UpsertMoves(ctx context.Context, userID int64, moves []model.Move) error
	UpsertWorkout(ctx context.Context, userID int64, w model.Workout) error
	UpsertHiitWorkout(ctx context.Context, userID int64, w model.HiitWorkout) error
	UpsertDataset(ctx context.Context, userID int64, ds model.Dataset) error
	LoadDataset(ctx context.Context, userID int64) (model.Dataset, error)
	Ping(ctx context.Context) error
}
