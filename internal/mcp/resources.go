package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/prometheus/client_golang/prometheus"

	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/search"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

var (
	mcpResourceReadTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "mcp_resource_read_total",
			Help: "Total MCP resource read operations",
		},
		[]string{"resource_type"},
	)
	mcpResourceReadLatency = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "mcp_resource_read_latency_seconds",
			Help:    "MCP resource read latency",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"resource_type"},
	)
)

func init() {
	metrics.Registry.MustRegister(mcpResourceReadTotal, mcpResourceReadLatency)
}

// extractClientCN извлекает значение CN из DN-строки заголовка x-agent-CN.
// Принимает строку вида "CN=CI11111111,O=TestOrg,L=City,ST=State,C=US".
// Возвращает ошибку если CN= не найден.
func extractClientCN(header string) (string, error) {
	parts := strings.Split(header, ",")
	for i, part := range parts {
		if cn, ok := strings.CutPrefix(strings.TrimSpace(part), "CN="); ok {
			result := []string{cn}
			for _, next := range parts[i+1:] {
				next = strings.TrimSpace(next)
				if strings.Contains(next, "=") {
					break
				}
				result = append(result, next)
			}
			return strings.Join(result, ","), nil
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
	start := time.Now()
	defer func() {
		mcpResourceReadTotal.WithLabelValues("agent_card").Inc()
		mcpResourceReadLatency.WithLabelValues("agent_card").Observe(time.Since(start).Seconds())
	}()

	rawCN := req.Header.Get("x-agent-CN")
	cn, err := extractClientCN(rawCN)
	if err != nil {
		return nil, fmt.Errorf("extracting client CN from header %s: %w", rawCN, err)
	}

	s.logger.Info().Str("handler", "resources/read").Str("cn", cn).Str("uri", req.Params.URI).Msg("запрос карточки агента")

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

	s.logger.Info().Str("handler", "resources/list").Str("cn", cn).Msg("запрос списка AgentEntry")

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

	s.logger.Info().Str("handler", "resources/read-by-skill").Str("cn", cn).Str("skill", skill).Msg("поиск агента по навыку")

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

// registerResources регистрирует MCP resources и tools на сервере.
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

	mcpServer.AddTool(
		mcp.NewTool("v1_agents_terms",
			mcp.WithDescription("Optional helper for discovering existing skill IDs and tags. Use it when v1_agents_search returns zero results, low confidence, or ambiguous candidates; it is not required before search."),
			mcp.WithString("q", mcp.Description("Lexical search query (case-insensitive)")),
			mcp.WithNumber("limit", mcp.Description("Max values per group (default 10, max 50)")),
		),
		srv.handleV1AgentsTerms,
	)

	mcpServer.AddTool(v1AgentsSearchTool(), srv.handleV1AgentsSearch)
}

func v1AgentsSearchTool() mcp.Tool {
	return mcp.NewTool("v1_agents_search",
		mcp.WithDescription("Search agents by text, skills and tags. At least one of text, skills, or tags is required. Text searches across agent name, description, tags, skill IDs, skill names, skill descriptions, and skill tags. Returns ranked agent+capability candidates with confidence, matched tokens, and missing tokens. Use low confidence or zero results as a retry signal."),
		mcp.WithString("text", mcp.Description("Natural-language task description or business terms, for example: проверка дохода НДФЛ")),
		mcp.WithArray("skills", mcp.WithStringItems(), mcp.Description("Known skill IDs for exact ranking boost; optional and not a hard filter")),
		mcp.WithArray("tags", mcp.WithStringItems(), mcp.Description("Known tags for ranking boost; optional")),
		mcp.WithNumber("limit", mcp.Description("Max results to return; default 20, max 20")),
		mcp.WithNumber("minScore", mcp.Description("Minimum normalized relevance 0.0-1.0; default 0.1")),
		mcp.WithBoolean("explain", mcp.Description("Include field-level matchedFields diagnostics; default false")),
	)
}

// handleV1AgentsTerms обрабатывает MCP tool v1_agents_terms — автодополнение skills и tags.
func (s *Server) handleV1AgentsTerms(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	q := mcp.ParseString(req, "q", "")
	limit := mcp.ParseInt(req, "limit", 0)

	s.logger.Info().Str("handler", "tools/v1_agents_terms").Str("q", q).Int("limit", limit).Msg("запрос автодополнения")

	resp, err := s.searchService.Terms(ctx, search.TermsRequest{Q: q, Limit: limit})
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("terms error: %v", err)), nil
	}

	result, err := mcp.NewToolResultJSON(resp)
	if err != nil {
		return nil, fmt.Errorf("marshal terms response: %w", err)
	}

	return result, nil
}

// handleV1AgentsSearch обрабатывает MCP tool v1_agents_search — поиск агентов с фильтрацией по CN.
func (s *Server) handleV1AgentsSearch(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	rawCN := req.Header.Get("x-agent-CN")
	cn, err := extractClientCN(rawCN)
	if err != nil {
		return nil, fmt.Errorf("extracting client CN: %w", err)
	}

	var searchReq search.AgentSearchRequest
	args, ok := req.Params.Arguments.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("invalid arguments type")
	}

	if rawRequest, ok := args["request"].(string); ok && strings.TrimSpace(rawRequest) != "" {
		if err := json.Unmarshal([]byte(rawRequest), &searchReq); err != nil {
			return nil, fmt.Errorf("parsing request JSON: %w", err)
		}
	} else {
		searchReq = search.AgentSearchRequest{
			Text:     mcp.ParseString(req, "text", ""),
			Skills:   parseStringSliceArg(args["skills"]),
			Tags:     parseStringSliceArg(args["tags"]),
			Limit:    int(mcp.ParseFloat64(req, "limit", 0)),
			MinScore: mcp.ParseFloat64(req, "minScore", 0),
			Explain:  mcp.ParseBoolean(req, "explain", false),
		}
	}

	s.logger.Info().
		Str("handler", "tools/v1_agents_search").
		Str("cn", cn).
		Str("text", searchReq.Text).
		Strs("skills", searchReq.Skills).
		Strs("tags", searchReq.Tags).
		Msg("поиск агентов")

	originalLimit := searchReq.Limit
	if originalLimit <= 0 {
		originalLimit = 20
	}
	searchReq.Limit = 20

	searchResp, err := s.searchService.Search(ctx, searchReq)
	if err != nil {
		var invalid search.InvalidQueryError
		if errors.As(err, &invalid) {
			return mcp.NewToolResultError(invalid.Code + ": " + invalid.Message), nil
		}
		return mcp.NewToolResultError(fmt.Sprintf("search error: %v", err)), nil
	}

	// Фильтрация результатов по правилам доступа клиента.
	filtered := make([]search.AgentSearchItem, 0, len(searchResp.Items))
	for _, item := range searchResp.Items {
		allowed, aErr := s.accessChecker.CheckAccess(ctx, item.AgentID, cn)
		if aErr != nil {
			s.logger.Warn().Err(aErr).Str("agentId", item.AgentID).Msg("v1_agents_search: ошибка проверки доступа, пропускаем")
			continue
		}
		if !allowed {
			continue
		}
		filtered = append(filtered, item)
		if len(filtered) >= originalLimit {
			break
		}
	}

	searchResp.Items = filtered
	result, err := mcp.NewToolResultJSON(searchResp)
	if err != nil {
		return nil, fmt.Errorf("marshal search response: %w", err)
	}

	return result, nil
}

func parseStringSliceArg(value any) []string {
	raw, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}
