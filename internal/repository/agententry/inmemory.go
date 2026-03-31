package agententry

import (
	"context"
	"fmt"
	"slices"
	"sync"

	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
)

// MemoryCache — потокобезопасная in-memory реализация Repository для AgentEntry.
//
// Три карты обеспечивают O(1) для всех операций:
//   - byNsName     — основное хранилище объектов, ключ контроллера (namespace/name)
//   - uriToNsNames — индекс по бизнес-ключу (agentId/protocol/version), учитывает коллизии
//   - nsNameToURI  — обратный индекс для O(1) Delete без перебора uriToNsNames
type MemoryCache struct {
	mu sync.RWMutex

	byNsName     map[string]v1alpha2.AgentEntry // nsName → объект (копия)
	uriToNsNames map[string][]string            // uri → []nsName (список для коллизий)
	nsNameToURI  map[string]string              // nsName → uri (reverse map)
}

// NewMemoryCache создаёт новый экземпляр MemoryCache.
func NewMemoryCache() *MemoryCache {
	return &MemoryCache{
		byNsName:     make(map[string]v1alpha2.AgentEntry),
		uriToNsNames: make(map[string][]string),
		nsNameToURI:  make(map[string]string),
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

	// nsName уже в кеше и его uri изменился — убираем из старого списка
	if oldURI, ok := m.nsNameToURI[nsName]; ok && oldURI != newURI {
		m.uriToNsNames[oldURI] = removeFromSlice(m.uriToNsNames[oldURI], nsName)
		if len(m.uriToNsNames[oldURI]) == 0 {
			delete(m.uriToNsNames, oldURI)
		}
	}

	m.byNsName[nsName] = obj

	// проверка на дубликат защищает от повторного Upsert с тем же nsName и uri (idempotent);
	// O(k) где k — число коллизий по uri, на практике зачастую k=1
	if !slices.Contains(m.uriToNsNames[newURI], nsName) {
		m.uriToNsNames[newURI] = append(m.uriToNsNames[newURI], nsName)
	}

	m.nsNameToURI[nsName] = newURI
	return nil
}

// Delete удаляет запись по nsName. Работает корректно в обоих случаях:
// при DeletionTimestamp (объект ещё есть в k8s) и IsNotFound (объект уже удалён из k8s).
// Никогда не возвращает ошибку.
func (m *MemoryCache) Delete(_ context.Context, nsName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if uri, ok := m.nsNameToURI[nsName]; ok {
		m.uriToNsNames[uri] = removeFromSlice(m.uriToNsNames[uri], nsName)
		if len(m.uriToNsNames[uri]) == 0 {
			delete(m.uriToNsNames, uri)
		}
		delete(m.nsNameToURI, nsName)
	}

	delete(m.byNsName, nsName)
	return nil
}

// Get возвращает объект по uri (agentId/protocol/agentVersion) — ключ MCP сервера.
// При коллизии (несколько объектов с одинаковым uri) возвращает первый добавленный.
func (m *MemoryCache) Get(_ context.Context, uri string) (v1alpha2.AgentEntry, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	nsNames, ok := m.uriToNsNames[uri]
	if !ok || len(nsNames) == 0 {
		return v1alpha2.AgentEntry{}, false, nil
	}

	// MVP: при коллизии (len(nsNames) > 1) возвращаем первый добавленный объект.
	return m.byNsName[nsNames[0]], true, nil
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

// removeFromSlice удаляет первое вхождение val из slice.
func removeFromSlice(slice []string, val string) []string {
	for i, v := range slice {
		if v == val {
			return slices.Delete(slice, i, i+1)
		}
	}
	return slice
}
