package accessrule

import (
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository"
)

// MemoryCache — in-memory реализация Repository для AgentEntryAccessRuleSlice.
type MemoryCache = repository.MemoryCache[v1alpha2.AgentEntryAccessRuleSlice]

// NewMemoryCache создаёт новый экземпляр MemoryCache.
func NewMemoryCache() *MemoryCache {
	return repository.NewMemoryCache[v1alpha2.AgentEntryAccessRuleSlice]()
}
