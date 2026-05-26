package agententry

import (
	"context"

	"portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository"
)

// Reader — интерфейс чтения для MCP сервера.
// Расширяет BaseReader методом GetBySkill для поиска по навыку.
type Reader interface {
	repository.BaseReader[EntryKey, v1alpha2.AgentEntry]
	// GetBySkill возвращает AgentEntry, у которых skill присутствует в agentCard JSON.
	// При коллизиях (несколько агентов с одним skill) возвращает все.
	GetBySkill(ctx context.Context, skill string) ([]v1alpha2.AgentEntry, error)
}

// Repository — полный интерфейс для контроллера.
// KRead=EntryKey (бизнес-ключ для Get), KWrite=string (nsName для Upsert/Delete).
type Repository = repository.BaseRepository[EntryKey, string, v1alpha2.AgentEntry]
