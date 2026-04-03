package threadsafe

import (
	"context"
	"sync"
)

// Map — потокобезопасная обобщённая map[K]T.
// Хранит значения по ключу с защитой через RWMutex.
// Пригодна для переиспользования в любом репозитории.
type Map[K comparable, T any] struct {
	mu   sync.RWMutex
	data map[K]T
}

// NewMap создаёт новый экземпляр Map.
func NewMap[K comparable, T any]() *Map[K, T] {
	return &Map[K, T]{
		data: make(map[K]T),
	}
}

// Get возвращает значение по ключу.
// Если ключ не найден — возвращает false.
func (m *Map[K, T]) Get(_ context.Context, key K) (T, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	v, ok := m.data[key]
	return v, ok, nil
}

// List возвращает срез всех значений. Никогда не возвращает nil.
func (m *Map[K, T]) List(_ context.Context) ([]T, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]T, 0, len(m.data))
	for _, v := range m.data {
		result = append(result, v)
	}
	return result, nil
}

// Upsert добавляет или обновляет значение по ключу.
func (m *Map[K, T]) Upsert(_ context.Context, key K, v T) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.data[key] = v
	return nil
}

// Delete удаляет значение по ключу. Никогда не возвращает ошибку.
func (m *Map[K, T]) Delete(_ context.Context, key K) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.data, key)
	return nil
}
