package repository

import "context"

// BaseReader — универсальный интерфейс чтения.
type BaseReader[T any] interface {
	Get(ctx context.Context, key string) (T, bool, error)
	List(ctx context.Context) ([]T, error)
}

// BaseRepository — универсальный интерфейс репозитория.
type BaseRepository[T any] interface {
	BaseReader[T]
	Upsert(ctx context.Context, key string, entry T) error
	Delete(ctx context.Context, key string) error
}
