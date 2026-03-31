package agententry

import (
	"context"
	"sync"

	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
)

// MemoryCache — потокобезопасная in-memory реализация Repository для AgentEntry.
//
// Две карты обеспечивают O(1) для всех операций:
//   - byNsName     — основное хранилище объектов, ключ контроллера (namespace/name)
//   - keyToNsNames — индекс по бизнес-ключу EntryKey (учитываются коллизии вида "один ключ - несколько namespacedNames")
type MemoryCache struct {
	mu sync.RWMutex

	byNsName     map[string]v1alpha2.AgentEntry  // nsName → объект (копия)
	keyToNsNames map[EntryKey]map[string]struct{} // EntryKey → set of nsNames
}

// NewMemoryCache создаёт новый экземпляр MemoryCache.
func NewMemoryCache() *MemoryCache {
	return &MemoryCache{
		byNsName:     make(map[string]v1alpha2.AgentEntry),
		keyToNsNames: make(map[EntryKey]map[string]struct{}),
	}
}

// entryKeyFrom формирует EntryKey из полей spec объекта.
func entryKeyFrom(obj *v1alpha2.AgentEntry) EntryKey {
	return EntryKey{
		AgentId:  obj.Spec.AgentId,
		Protocol: obj.Spec.Protocol,
		Version:  obj.Spec.AgentVersion,
	}
}

// Upsert добавляет или обновляет запись. Ключ — nsName (namespace/name).
// Корректно обрабатывает изменение EntryKey при обновлении объекта.
func (m *MemoryCache) Upsert(_ context.Context, nsName string, obj v1alpha2.AgentEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	newKey := entryKeyFrom(&obj)

	// если nsName уже в кеше, вычисляем старый ключ из хранимого объекта
	if old, ok := m.byNsName[nsName]; ok {
		// ключ изменился — убираем nsName из старого set
		if oldKey := entryKeyFrom(&old); oldKey != newKey {
			delete(m.keyToNsNames[oldKey], nsName)

			if len(m.keyToNsNames[oldKey]) == 0 {
				delete(m.keyToNsNames, oldKey)
			}
		}
	}

	m.byNsName[nsName] = obj

	if m.keyToNsNames[newKey] == nil {
		m.keyToNsNames[newKey] = make(map[string]struct{})
	}
	m.keyToNsNames[newKey][nsName] = struct{}{}

	return nil
}

// Delete удаляет запись по nsName. Работает корректно в обоих случаях:
// при DeletionTimestamp (объект ещё есть в k8s) и IsNotFound (объект уже удалён из k8s).
// Никогда не возвращает ошибку.
func (m *MemoryCache) Delete(_ context.Context, nsName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if old, ok := m.byNsName[nsName]; ok {
		key := entryKeyFrom(&old)
		delete(m.keyToNsNames[key], nsName)

		if len(m.keyToNsNames[key]) == 0 {
			delete(m.keyToNsNames, key)
		}
	}

	delete(m.byNsName, nsName)

	return nil
}

// Get возвращает объект по EntryKey — ключ MCP сервера.
// При коллизии (несколько объектов с одинаковым ключом) возвращает произвольный объект из множества.
func (m *MemoryCache) Get(_ context.Context, key EntryKey) (v1alpha2.AgentEntry, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	nsNames, ok := m.keyToNsNames[key]
	if !ok || len(nsNames) == 0 {
		return v1alpha2.AgentEntry{}, false, nil
	}

	// MVP: при коллизии (len(nsNames) > 1) возвращаем произвольный объект из множества.
	for nsName := range nsNames {
		return m.byNsName[nsName], true, nil
	}

	return v1alpha2.AgentEntry{}, false, nil
}

// List возвращает копии всех объектов. Никогда не возвращает nil срез.
func (m *MemoryCache) List(_ context.Context) ([]v1alpha2.AgentEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]v1alpha2.AgentEntry, 0, len(m.byNsName))
	for _, obj := range m.byNsName {
		result = append(result, obj)
	}

	return result, nil
}
