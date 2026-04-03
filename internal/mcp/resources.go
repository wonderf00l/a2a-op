package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
)

// extractClientCN извлекает значение CN из DN-строки заголовка x-agent-CN.
// Принимает строку вида "CN=CI11111111,O=TestOrg,L=City,ST=State,C=US".
// Возвращает ошибку если CN= не найден.
func extractClientCN(header string) (string, error) {
	for _, part := range strings.Split(header, ",") {
		if cn, ok := strings.CutPrefix(strings.TrimSpace(part), "CN="); ok {
			return cn, nil
		}
	}
	return "", errors.New("CN не найден")
}

// parseAgentURI разбирает URI вида "agent://{agentId}/{protocol}/{agentVersion}" в agententry.EntryKey.
// Возвращает ошибку, если формат не соответствует ожидаемому.
func parseAgentURI(uri string) (agententry.EntryKey, error) {
	const scheme = "agent://"

	path, ok := strings.CutPrefix(uri, scheme)
	if !ok {
		return agententry.EntryKey{}, fmt.Errorf("неверная схема URI %q: ожидается agent://", uri)
	}

	parts := strings.SplitN(path, "/", 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return agententry.EntryKey{}, fmt.Errorf("неверный формат URI %q: ожидается agent://agentId/protocol/version", uri)
	}

	return agententry.EntryKey{AgentId: parts[0], Protocol: parts[1], Version: parts[2]}, nil
}

// registerResources регистрирует MCP resources на сервере.
// Подключает read handler через шаблон и list hook для динамической фильтрации по доступу.
func registerResources(srv *Server, mcpServer *mcpserver.MCPServer) {
	template := mcp.NewResourceTemplate(
		"agent://{agentId}/{protocol}/{agentVersion}",
		"AgentEntry",
		mcp.WithTemplateDescription("Карточка агента A2A"),
		mcp.WithTemplateMIMEType("application/json"),
	)

	mcpServer.GetHooks().AddAfterInitialize(func(ctx context.Context, _ any, message *mcp.InitializeRequest, _ *mcp.InitializeResult) {
		srv.logger.Debug().
			Str("handler", "initialize").
			Str("clientName", message.Params.ClientInfo.Name).
			Str("clientVersion", message.Params.ClientInfo.Version).
			Str("protocolVersion", message.Params.ProtocolVersion).
			Msg("инициализация соединения")
	})

	mcpServer.AddResourceTemplate(template,
		func(ctx context.Context, req mcp.ReadResourceRequest) ([]mcp.ResourceContents, error) {

			rawCN := req.Header.Get("x-agent-CN")
			cn, err := extractClientCN(rawCN)
			if err != nil {
				return nil, fmt.Errorf("извлечение client CN из заголовка %s: %w", rawCN, err)
			}

			log := srv.logger.With().Str("handler", "resources/read").Str("uri", req.Params.URI).Str("cn", cn).Logger()
			log.Debug().Msg("запрос карточки агента")

			key, err := parseAgentURI(req.Params.URI)
			if err != nil {
				return nil, fmt.Errorf("парсинг запрашиваемого agent uri: %w", err)
			}

			allowed, err := srv.accessChecker.CheckAccess(ctx, key.AgentId, cn)
			if err != nil {
				return nil, fmt.Errorf("проверка доступа к карточке агента %s: %w", key, err)
			}
			if !allowed {
				return nil, fmt.Errorf("доступ к карточке агента %s запрещён клиенту с CN %q", key, cn)
			}

			entry, found, err := srv.agentsReader.Get(ctx, key)
			if err != nil {
				return nil, fmt.Errorf("получение AgentEntry: %w", err)
			}
			if !found {
				return nil, fmt.Errorf("AgentEntry %s не найден", key)
			}

			return []mcp.ResourceContents{
				mcp.TextResourceContents{
					URI:      req.Params.URI,
					MIMEType: "application/json",
					Text:     entry.Spec.AgentCard,
				},
			}, nil
		})

	mcpServer.GetHooks().AddAfterListResources(
		func(ctx context.Context, _ any, message *mcp.ListResourcesRequest, result *mcp.ListResourcesResult) {

			cn, err := extractClientCN(message.Header.Get("x-agent-CN"))
			if err != nil {
				srv.logger.Error().Err(err).Msg("ошибка извлечения client CN")

				return
			}

			log := srv.logger.With().Str("handler", "resources/list").Str("cn", cn).Logger()
			log.Debug().Msg("запрос списка AgentEntry")

			entries, err := srv.agentsReader.List(ctx)
			if err != nil {
				srv.logger.Error().Err(err).Msg("ошибка получения AgentEntry")

				return
			}

			resources := make([]mcp.Resource, 0, len(entries))
			for _, entry := range entries {
				allowed, err := srv.accessChecker.CheckAccess(ctx, entry.Spec.AgentId, cn)
				if err != nil {
					srv.logger.Error().Err(err).Str("agentId", entry.Spec.AgentId).Msg("resources/list: ошибка проверки доступа")
					continue
				}

				if !allowed {
					continue
				}

				uri := fmt.Sprintf("agent://%s/%s/%s", entry.Spec.AgentId, entry.Spec.Protocol, entry.Spec.AgentVersion)
				resources = append(resources, mcp.NewResource(uri, entry.Spec.Name, mcp.WithMIMEType("application/json")))
			}

			result.Resources = resources

			log.Debug().Int("count", len(resources)).Msg("список AgentEntry сформирован")
		})
}
