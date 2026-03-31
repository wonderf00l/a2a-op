package agententry

import (
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository"
)

// Reader — интерфейс чтения для MCP сервера.
type Reader = repository.BaseReader[EntryKey, v1alpha2.AgentEntry]

// Repository — полный интерфейс для контроллера.
// KRead=EntryKey (бизнес-ключ для Get), KWrite=string (nsName для Upsert/Delete).
type Repository = repository.BaseRepository[EntryKey, string, v1alpha2.AgentEntry]
