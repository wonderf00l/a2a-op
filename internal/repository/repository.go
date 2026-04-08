package repository

import "context"

// BaseReader — универсальный интерфейс чтения.
type BaseReader[K comparable, T any] interface {
	Get(ctx context.Context, key K) (T, bool, error)
	List(ctx context.Context) ([]T, error)
}

// BaseRepository — универсальный интерфейс репозитория.
// KRead — ключ для Get (бизнес-ключ, например EntryKey).
// KWrite — ключ для Upsert/Delete (внутренний ключ, например nsName string).
type BaseRepository[KRead comparable, KWrite comparable, T any] interface {
	BaseReader[KRead, T]
	Upsert(ctx context.Context, key KWrite, entry T) error
	Delete(ctx context.Context, key KWrite) error
}
