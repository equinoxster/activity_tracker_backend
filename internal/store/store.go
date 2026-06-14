// internal/store/store.go
package store

import (
	"context"

	"training-calculator-backup/internal/model"
)

// Store is the persistence boundary consumed by the HTTP layer.
type Store interface {
	UpsertMoves(ctx context.Context, moves []model.Move) error
	UpsertWorkout(ctx context.Context, w model.Workout) error
	UpsertHiitWorkout(ctx context.Context, w model.HiitWorkout) error
	UpsertDataset(ctx context.Context, ds model.Dataset) error
	LoadDataset(ctx context.Context) (model.Dataset, error)
	Ping(ctx context.Context) error
}
