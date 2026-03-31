package mcp

import (
	"fmt"
	"strings"

	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
)

// parseEntryKey разбирает URI вида "agentId/protocol/version" в agententry.EntryKey.
// Возвращает ошибку, если формат не соответствует ожидаемому.
func parseEntryKey(uri string) (agententry.EntryKey, error) {
	parts := strings.SplitN(uri, "/", 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return agententry.EntryKey{}, fmt.Errorf("неверный формат uri %q: ожидается agentId/protocol/version", uri)
	}
	return agententry.EntryKey{AgentId: parts[0], Protocol: parts[1], Version: parts[2]}, nil
}

// registerResources регистрирует MCP resources на сервере.
// при запросе проверять доступ через accessChecker, затем запрашивать
// карточки через agents по agentId и конвертировать в MCP resources на лету.
func registerResources(_ *Server) {}
