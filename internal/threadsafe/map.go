package threadsafe

import (
	"context"
	"sync"
)

// Map — потокобезопасная обобщённая map[string]T.
// Хранит значения по ключу с защитой через RWMutex.
// Пригодна для переиспользования в любом репозитории.
type Map[T any] struct {
	mu   sync.RWMutex
	data map[string]T
}

// NewMap создаёт новый экземпляр Map.
func NewMap[T any]() *Map[T] {
	return &Map[T]{
		data: make(map[string]T),
	}
}

// Get возвращает значение по ключу.
// Если ключ не найден — возвращает false.
func (m *Map[T]) Get(_ context.Context, key string) (T, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	v, ok := m.data[key]
	return v, ok, nil
}

// List возвращает срез всех значений. Никогда не возвращает nil.
func (m *Map[T]) List(_ context.Context) ([]T, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]T, 0, len(m.data))
	for _, v := range m.data {
		result = append(result, v)
	}
	return result, nil
}

// Upsert добавляет или обновляет значение по ключу.
func (m *Map[T]) Upsert(_ context.Context, key string, v T) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.data[key] = v
	return nil
}

// Delete удаляет значение по ключу. Никогда не возвращает ошибку.
func (m *Map[T]) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.data, key)
	return nil
}
