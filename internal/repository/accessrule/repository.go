package accessrule

import (
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository"
)

// Reader — интерфейс чтения для MCP сервера.
type Reader = repository.BaseReader[v1alpha2.AgentEntryAccessRuleSlice]

// Repository — полный интерфейс для контроллера.
type Repository = repository.BaseRepository[v1alpha2.AgentEntryAccessRuleSlice]
