package repository

import (
	"context"
	"sync"
)

// MemoryCache — потокобезопасная in-memory реализация BaseRepository.
// Хранит записи по значению, исключая внешние мутации через указатели.
type MemoryCache[T any] struct {
	mu   sync.RWMutex
	data map[string]T
}

// NewMemoryCache создаёт новый экземпляр MemoryCache.
func NewMemoryCache[T any]() *MemoryCache[T] {
	return &MemoryCache[T]{
		data: make(map[string]T),
	}
}

// Get возвращает копию записи по ключу.
// Если запись не найдена — возвращает false.
func (m *MemoryCache[T]) Get(_ context.Context, key string) (T, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	entry, ok := m.data[key]
	return entry, ok, nil
}

// List возвращает срез копий всех записей.
// Никогда не возвращает nil срез.
func (m *MemoryCache[T]) List(_ context.Context) ([]T, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]T, 0, len(m.data))
	for _, entry := range m.data {
		result = append(result, entry)
	}
	return result, nil
}

// Upsert добавляет или обновляет запись по ключу.
func (m *MemoryCache[T]) Upsert(_ context.Context, key string, entry T) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.data[key] = entry
	return nil
}

// Delete удаляет запись по ключу. Никогда не возвращает ошибку.
func (m *MemoryCache[T]) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.data, key)
	return nil
}
