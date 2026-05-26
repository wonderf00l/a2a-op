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
	return "", errors.New("CN not found")
}

// parseAgentURI разбирает URI вида "agent://{agentId}/{protocol}/{agentVersion}" в agententry.EntryKey.
// Возвращает ошибку, если формат не соответствует ожидаемому.
func parseAgentURI(uri string) (agententry.EntryKey, error) {
	const scheme = "agent://"

	path, ok := strings.CutPrefix(uri, scheme)
	if !ok {
		return agententry.EntryKey{}, fmt.Errorf("invalid URI scheme %q: expected agent://", uri)
	}

	parts := strings.SplitN(path, "/", 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return agententry.EntryKey{}, fmt.Errorf("invalid URI format %q: expected agent://agentId/protocol/version", uri)
	}

	return agententry.EntryKey{AgentId: parts[0], Protocol: parts[1], Version: parts[2]}, nil
}

// handleReadResource обрабатывает запрос на чтение карточки агента по URI.
func (s *Server) handleReadResource(ctx context.Context, req mcp.ReadResourceRequest) ([]mcp.ResourceContents, error) {
	rawCN := req.Header.Get("x-agent-CN")
	cn, err := extractClientCN(rawCN)
	if err != nil {
		return nil, fmt.Errorf("extracting client CN from header %s: %w", rawCN, err)
	}

	s.logger.Debug().Str("handler", "resources/read").Str("cn", cn).Str("uri", req.Params.URI).Msg("запрос карточки агента")

	key, err := parseAgentURI(req.Params.URI)
	if err != nil {
		return nil, fmt.Errorf("parsing requested agent URI: %w", err)
	}

	allowed, err := s.accessChecker.CheckAccess(ctx, key.AgentId, cn)
	if err != nil {
		return nil, fmt.Errorf("checking access to agent card %s: %w", key, err)
	}
	if !allowed {
		return nil, fmt.Errorf("access to agent card %s denied", key)
	}

	entry, found, err := s.agentsReader.Get(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("getting AgentEntry: %w", err)
	}
	if !found {
		return nil, fmt.Errorf("AgentEntry %s not found", key)
	}

	return []mcp.ResourceContents{
		mcp.TextResourceContents{
			URI:      req.Params.URI,
			MIMEType: "application/json",
			Text:     entry.Spec.AgentCard,
		},
	}, nil
}

// handleListResources формирует список AgentEntry, доступных клиенту.
func (s *Server) handleListResources(
	ctx context.Context, _ any, message *mcp.ListResourcesRequest, result *mcp.ListResourcesResult,
) {
	cn, err := extractClientCN(message.Header.Get("x-agent-CN"))
	if err != nil {
		s.logger.Error().Err(err).Msg("ошибка извлечения client CN")

		return
	}

	s.logger.Debug().Str("handler", "resources/list").Str("cn", cn).Msg("запрос списка AgentEntry")

	entries, err := s.agentsReader.List(ctx)
	if err != nil {
		s.logger.Error().Err(err).Msg("ошибка получения AgentEntry")

		return
	}

	resources := make([]mcp.Resource, 0, len(entries))
	for _, entry := range entries {
		allowed, err := s.accessChecker.CheckAccess(ctx, entry.Spec.AgentId, cn)
		if err != nil {
			s.logger.Error().Err(err).Str("agentId", entry.Spec.AgentId).Msg("resources/list: ошибка проверки доступа")
			continue
		}

		if !allowed {
			continue
		}

		uri := fmt.Sprintf("agent://%s/%s/%s", entry.Spec.AgentId, entry.Spec.Protocol, entry.Spec.AgentVersion)
		resources = append(resources, mcp.NewResource(uri, entry.Spec.Name, mcp.WithMIMEType("application/json")))
	}

	result.Resources = resources
}

// parseSkillURI извлекает skill из URI вида "agent-by-skill://{skill}".
func parseSkillURI(uri string) (string, error) {
	const scheme = "agent-by-skill://"
	skill, ok := strings.CutPrefix(uri, scheme)
	if !ok || skill == "" {
		return "", fmt.Errorf("invalid URI %q: expected agent-by-skill://<skill>", uri)
	}
	return skill, nil
}

// handleReadAgentBySkill resolves the URI to a skill, finds the first allowed
// AgentEntry exposing it, and returns its AgentCard JSON.
func (s *Server) handleReadAgentBySkill(ctx context.Context, req mcp.ReadResourceRequest) ([]mcp.ResourceContents, error) {
	rawCN := req.Header.Get("x-agent-CN")
	cn, err := extractClientCN(rawCN)
	if err != nil {
		return nil, fmt.Errorf("extract CN: %w", err)
	}

	skill, err := parseSkillURI(req.Params.URI)
	if err != nil {
		return nil, err
	}

	s.logger.Debug().Str("handler", "resources/read-by-skill").Str("cn", cn).Str("skill", skill).Msg("поиск агента по навыку")

	entries, err := s.agentsReader.GetBySkill(ctx, skill)
	if err != nil {
		return nil, fmt.Errorf("get by skill: %w", err)
	}

	// Выбираем первый доступный entry.
	for _, entry := range entries {
		allowed, aErr := s.accessChecker.CheckAccess(ctx, entry.Spec.AgentId, cn)
		if aErr != nil {
			s.logger.Warn().Err(aErr).Str("agentId", entry.Spec.AgentId).Msg("ошибка проверки доступа, пропускаем")
			continue
		}
		if !allowed {
			continue
		}
		return []mcp.ResourceContents{
			mcp.TextResourceContents{
				URI:      req.Params.URI,
				MIMEType: "application/json",
				Text:     entry.Spec.AgentCard,
			},
		}, nil
	}

	return nil, fmt.Errorf("no accessible agent with skill %q", skill)
}

// registerResources регистрирует MCP resources на сервере.
// Подключает read handler через шаблон и list hook для динамической фильтрации по доступу.
func registerResources(srv *Server, mcpServer *mcpserver.MCPServer) {
	template := mcp.NewResourceTemplate(
		"agent://{agentId}/{protocol}/{agentVersion}",
		"AgentEntry",
		mcp.WithTemplateDescription("A2A agent card"),
		mcp.WithTemplateMIMEType("application/json"),
	)

	skillTemplate := mcp.NewResourceTemplate(
		"agent-by-skill://{skill}",
		"AgentEntryBySkill",
		mcp.WithTemplateDescription("Find an A2A agent card by skill ID"),
		mcp.WithTemplateMIMEType("application/json"),
	)

	mcpServer.AddResourceTemplate(template, srv.handleReadResource)
	mcpServer.AddResourceTemplate(skillTemplate, srv.handleReadAgentBySkill)
	mcpServer.GetHooks().AddAfterListResources(srv.handleListResources)
}
