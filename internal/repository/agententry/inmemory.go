package agententry

import (
	"context"
	"fmt"
	"sync"

	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
)

// MemoryCache — потокобезопасная in-memory реализация Repository для AgentEntry.
//
// Две карты обеспечивают O(1) для всех операций:
//   - byNsName     — основное хранилище объектов, ключ контроллера (namespace/name)
//   - uriToNsNames — индекс по бизнес-ключу (agentId/protocol/version),
type MemoryCache struct {
	mu sync.RWMutex

	byNsName     map[string]v1alpha2.AgentEntry // nsName → объект (копия)
	uriToNsNames map[string]map[string]struct{} // uri → set of nsNames (учитываются коллизии вида "один uri - несколько namespacedNames")
}

// NewMemoryCache создаёт новый экземпляр MemoryCache.
func NewMemoryCache() *MemoryCache {
	return &MemoryCache{
		byNsName:     make(map[string]v1alpha2.AgentEntry),
		uriToNsNames: make(map[string]map[string]struct{}),
	}
}

// buildURI формирует бизнес-ключ из полей spec объекта.
func buildURI(obj *v1alpha2.AgentEntry) string {
	return fmt.Sprintf("%s/%s/%s", obj.Spec.AgentId, obj.Spec.Protocol, obj.Spec.AgentVersion)
}

// Upsert добавляет или обновляет запись. Ключ — nsName (namespace/name).
// Корректно обрабатывает изменение uri при обновлении объекта.
func (m *MemoryCache) Upsert(_ context.Context, nsName string, obj v1alpha2.AgentEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	newURI := buildURI(&obj)

	// если nsName уже в кеше, вычисляем старый uri из хранимого объекта
	if old, ok := m.byNsName[nsName]; ok {
		// uri изменился — убираем nsName из старого set
		if oldURI := buildURI(&old); oldURI != newURI {
			delete(m.uriToNsNames[oldURI], nsName)

			if len(m.uriToNsNames[oldURI]) == 0 {
				delete(m.uriToNsNames, oldURI)
			}
		}
	}

	m.byNsName[nsName] = obj

	if m.uriToNsNames[newURI] == nil {
		m.uriToNsNames[newURI] = make(map[string]struct{})
	}
	m.uriToNsNames[newURI][nsName] = struct{}{}

	return nil
}

// Delete удаляет запись по nsName. Работает корректно в обоих случаях:
// при DeletionTimestamp (объект ещё есть в k8s) и IsNotFound (объект уже удалён из k8s).
// Никогда не возвращает ошибку.
func (m *MemoryCache) Delete(_ context.Context, nsName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if old, ok := m.byNsName[nsName]; ok {
		uri := buildURI(&old)
		delete(m.uriToNsNames[uri], nsName)

		if len(m.uriToNsNames[uri]) == 0 {
			delete(m.uriToNsNames, uri)
		}
	}

	delete(m.byNsName, nsName)

	return nil
}

// Get возвращает объект по uri (agentId/protocol/agentVersion) — ключ MCP сервера.
// При коллизии (несколько объектов с одинаковым uri) возвращает произвольный объект из множества.
func (m *MemoryCache) Get(_ context.Context, uri string) (v1alpha2.AgentEntry, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	nsNames, ok := m.uriToNsNames[uri]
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
