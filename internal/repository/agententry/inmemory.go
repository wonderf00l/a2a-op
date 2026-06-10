package agententry

import (
	"context"
	"encoding/json"
	"sync"

	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
)

// MemoryCache — потокобезопасная in-memory реализация Repository для AgentEntry.
//
// Три карты обеспечивают O(1) для всех операций:
//   - byNsName     — основное хранилище объектов, ключ контроллера (namespace/name)
//   - keyToNsNames — индекс по бизнес-ключу EntryKey (учитываются коллизии вида "один ключ - несколько namespacedNames")
//   - bySkill      — индекс по skill ID (из agentCard JSON), значение — множество nsNames
type MemoryCache struct {
	mu sync.RWMutex

	byNsName     map[string]v1alpha2.AgentEntry
	keyToNsNames map[EntryKey]map[string]struct{} // EntryKey → set of nsNames
	bySkill      map[string]map[string]struct{}   // skill ID → set of nsNames
}

// NewMemoryCache создаёт новый экземпляр MemoryCache.
func NewMemoryCache() *MemoryCache {
	return &MemoryCache{
		byNsName:     make(map[string]v1alpha2.AgentEntry),
		keyToNsNames: make(map[EntryKey]map[string]struct{}),
		bySkill:      make(map[string]map[string]struct{}),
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

// extractSkillsFromAgentCard парсит skill ID из agentCard JSON.
// Возвращает nil при пустом agentCard или ошибке разбора.
func extractSkillsFromAgentCard(agentCard string) []string {
	if agentCard == "" {
		return nil
	}
	var c struct {
		Skills []struct {
			ID string `json:"id"`
		} `json:"skills"`
	}
	if json.Unmarshal([]byte(agentCard), &c) != nil {
		return nil
	}
	ids := make([]string, 0, len(c.Skills))
	for _, s := range c.Skills {
		if s.ID != "" {
			ids = append(ids, s.ID)
		}
	}
	return ids
}

// removeFromSkillIndex удаляет nsName из индекса bySkill для заданного набора skills.
// Должен вызываться при удержании m.mu.Lock().
func (m *MemoryCache) removeFromSkillIndex(nsName string, skills []string) {
	for _, skill := range skills {
		delete(m.bySkill[skill], nsName)
		if len(m.bySkill[skill]) == 0 {
			delete(m.bySkill, skill)
		}
	}
}

// addToSkillIndex добавляет nsName в индекс bySkill для заданного набора skills.
// Должен вызываться при удержании m.mu.Lock().
func (m *MemoryCache) addToSkillIndex(nsName string, skills []string) {
	for _, skill := range skills {
		if m.bySkill[skill] == nil {
			m.bySkill[skill] = make(map[string]struct{})
		}
		m.bySkill[skill][nsName] = struct{}{}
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
		// убираем старые skill-записи
		m.removeFromSkillIndex(nsName, extractSkillsFromAgentCard(old.Spec.AgentCard))
	}

	m.byNsName[nsName] = obj

	if m.keyToNsNames[newKey] == nil {
		m.keyToNsNames[newKey] = make(map[string]struct{})
	}
	m.keyToNsNames[newKey][nsName] = struct{}{}

	// добавляем новые skill-записи
	m.addToSkillIndex(nsName, extractSkillsFromAgentCard(obj.Spec.AgentCard))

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

		m.removeFromSkillIndex(nsName, extractSkillsFromAgentCard(old.Spec.AgentCard))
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

// GetByNsName возвращает AgentEntry по ключу контроллера namespace/name.
func (m *MemoryCache) GetByNsName(_ context.Context, nsName string) (v1alpha2.AgentEntry, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	obj, ok := m.byNsName[nsName]
	if !ok {
		return v1alpha2.AgentEntry{}, false, nil
	}
	return obj, true, nil
}

// GetBySkill возвращает все AgentEntry, у которых skill присутствует в agentCard JSON.
// При коллизиях (несколько агентов с одним skill) возвращает все.
// Никогда не возвращает nil срез.
func (m *MemoryCache) GetBySkill(_ context.Context, skill string) ([]v1alpha2.AgentEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	nsNames, ok := m.bySkill[skill]
	if !ok || len(nsNames) == 0 {
		return []v1alpha2.AgentEntry{}, nil
	}

	result := make([]v1alpha2.AgentEntry, 0, len(nsNames))
	for nsName := range nsNames {
		if obj, exists := m.byNsName[nsName]; exists {
			result = append(result, obj)
		}
	}

	return result, nil
}
