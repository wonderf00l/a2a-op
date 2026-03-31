package repository

import "context"

// BaseReader — универсальный интерфейс чтения.
type BaseReader[K comparable, T any] interface {
	Get(ctx context.Context, key K) (T, bool, error)
	List(ctx context.Context) ([]T, error)
}

// BaseRepository — универсальный интерфейс репозитория.
type BaseRepository[K comparable, T any] interface {
	BaseReader[K, T]
	Upsert(ctx context.Context, key K, entry T) error
	Delete(ctx context.Context, key K) error
}
