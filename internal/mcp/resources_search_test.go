package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	accessmocks "portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/accessrule/mocks"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/search"
)

// makeSearchEntry создаёт AgentEntry с заданным agentID, именем и JSON карточкой.
func makeSearchEntry(agentID, name, card string) v1alpha2.AgentEntry {
	return v1alpha2.AgentEntry{
		ObjectMeta: metav1.ObjectMeta{Name: agentID},
		Spec: v1alpha2.AgentEntrySpec{
			Name:         name,
			AgentId:      agentID,
			AgentVersion: "1.0",
			Protocol:     "A2A",
			AgentCard:    card,
		},
	}
}

// makeEntry создаёт AgentEntry с именем, описанием и JSON карточкой.
func makeEntry(agentID, name, description, card string) v1alpha2.AgentEntry {
	return v1alpha2.AgentEntry{
		ObjectMeta: metav1.ObjectMeta{Name: agentID},
		Spec: v1alpha2.AgentEntrySpec{
			Name:         name,
			Description:  description,
			AgentId:      agentID,
			AgentVersion: "1.0",
			Protocol:     "A2A",
			AgentCard:    card,
		},
	}
}

func makeAllowRule(agentID, cn string) v1alpha2.AgentEntryAccessRuleSlice {
	return v1alpha2.AgentEntryAccessRuleSlice{
		Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
			Rules: []v1alpha2.AccessRule{
				{
					AgentEntry: v1alpha2.AccessRuleAgentEntry{AgentId: agentID},
					AccessList: []string{cn},
				},
			},
		},
	}
}

// newSearchTestServer создаёт Server с заданным searchService и mock accessrule.
func newSearchTestServer(
	t *testing.T,
	searchSvc *search.Service,
	cache *agententry.MemoryCache,
	rulesReader *accessmocks.MockReader[v1alpha2.AgentEntryAccessRuleSlice],
) *Server {
	t.Helper()
	return &Server{
		agentsReader:  cache,
		accessChecker: &AccessChecker{rulesReader: rulesReader},
		searchService: searchSvc,
		logger:        zerolog.Nop(),
	}
}

// buildToolRequest создаёт CallToolRequest с заданными аргументами и CN заголовком.
func buildToolRequest(cn string, args map[string]any) mcp.CallToolRequest {
	req := mcp.CallToolRequest{}
	req.Params.Arguments = args
	req.Header = http.Header{}
	if cn != "" {
		req.Header.Set("x-agent-CN", "CN="+cn)
	}
	return req
}

func TestHandleV1AgentsTerms(t *testing.T) {
	ctx := context.Background()

	cardWithSkills := func(skills ...string) string {
		type skillItem struct {
			ID string `json:"id"`
		}
		type cardStruct struct {
			Skills []skillItem `json:"skills"`
		}
		items := make([]skillItem, 0, len(skills))
		for _, s := range skills {
			items = append(items, skillItem{ID: s})
		}
		b, _ := json.Marshal(cardStruct{Skills: items})
		return string(b)
	}

	t.Run("returns skills matching query", func(t *testing.T) {
		svc := search.NewService()
		svc.UpsertAgent(makeSearchEntry("credit-agent", "Credit Agent", cardWithSkills("credit-check", "credit-history")))
		svc.UpsertAgent(makeSearchEntry("translate-agent", "Translate Agent", cardWithSkills("translate")))

		ctrl := gomock.NewController(t)
		mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
		cache := agententry.NewMemoryCache()

		srv := newSearchTestServer(t, svc, cache, mockRules)

		req := buildToolRequest("", map[string]any{"q": "credit"})
		result, err := srv.handleV1AgentsTerms(ctx, req)

		require.NoError(t, err)
		require.NotNil(t, result)
		require.False(t, result.IsError)
		require.Len(t, result.Content, 1)

		text, ok := result.Content[0].(mcp.TextContent)
		require.True(t, ok)

		var resp search.TermsResponse
		require.NoError(t, json.Unmarshal([]byte(text.Text), &resp))
		require.Contains(t, resp.Skills, "credit-check")
		require.Contains(t, resp.Skills, "credit-history")
		require.NotContains(t, resp.Skills, "translate")
	})

	t.Run("empty query returns all skills", func(t *testing.T) {
		svc := search.NewService()
		svc.UpsertAgent(makeSearchEntry("agent-a", "Agent A", cardWithSkills("skill-one")))
		svc.UpsertAgent(makeSearchEntry("agent-b", "Agent B", cardWithSkills("skill-two")))

		ctrl := gomock.NewController(t)
		mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
		cache := agententry.NewMemoryCache()

		srv := newSearchTestServer(t, svc, cache, mockRules)

		req := buildToolRequest("", map[string]any{})
		result, err := srv.handleV1AgentsTerms(ctx, req)

		require.NoError(t, err)
		require.NotNil(t, result)
		require.False(t, result.IsError)

		text, ok := result.Content[0].(mcp.TextContent)
		require.True(t, ok)

		var resp search.TermsResponse
		require.NoError(t, json.Unmarshal([]byte(text.Text), &resp))
		require.Contains(t, resp.Skills, "skill-one")
		require.Contains(t, resp.Skills, "skill-two")
	})
}

func TestHandleV1AgentsSearch(t *testing.T) {
	const (
		allowedAgent = "allowed-agent"
		deniedAgent  = "denied-agent"
		clientCN     = "CI11111111"
	)

	ctx := context.Background()

	allowRule := v1alpha2.AgentEntryAccessRuleSlice{
		Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
			Rules: []v1alpha2.AccessRule{
				{
					AgentEntry: v1alpha2.AccessRuleAgentEntry{AgentId: allowedAgent},
					AccessList: []string{clientCN},
				},
			},
		},
	}

	cardWithSkill := func(skill string) string {
		b, _ := json.Marshal(map[string]any{
			"skills": []map[string]any{{"id": skill}},
		})
		return string(b)
	}

	t.Run("allowed agent returned, denied filtered", func(t *testing.T) {
		svc := search.NewService()
		svc.UpsertAgent(makeSearchEntry(allowedAgent, "Allowed", cardWithSkill("translate")))
		svc.UpsertAgent(makeSearchEntry(deniedAgent, "Denied", cardWithSkill("translate")))

		ctrl := gomock.NewController(t)
		mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
		mockRules.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{allowRule}, nil).AnyTimes()

		cache := agententry.NewMemoryCache()
		srv := newSearchTestServer(t, svc, cache, mockRules)

		searchReqJSON, _ := json.Marshal(search.AgentSearchRequest{Skills: []string{"translate"}})
		req := buildToolRequest(clientCN, map[string]any{"request": string(searchReqJSON)})

		result, err := srv.handleV1AgentsSearch(ctx, req)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.False(t, result.IsError)

		text, ok := result.Content[0].(mcp.TextContent)
		require.True(t, ok)

		var resp search.AgentSearchResponse
		require.NoError(t, json.Unmarshal([]byte(text.Text), &resp))

		ids := make([]string, 0, len(resp.Items))
		for _, item := range resp.Items {
			ids = append(ids, item.AgentID)
		}
		require.Contains(t, ids, allowedAgent)
		require.NotContains(t, ids, deniedAgent)
	})

	t.Run("missing CN header returns error", func(t *testing.T) {
		svc := search.NewService()
		ctrl := gomock.NewController(t)
		mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
		cache := agententry.NewMemoryCache()
		srv := newSearchTestServer(t, svc, cache, mockRules)

		searchReqJSON, _ := json.Marshal(search.AgentSearchRequest{Skills: []string{"translate"}})
		req := buildToolRequest("", map[string]any{"request": string(searchReqJSON)}) // empty CN
		req.Header = http.Header{}                                                    // no CN header at all

		_, err := srv.handleV1AgentsSearch(ctx, req)
		require.Error(t, err)
	})
}

func TestHandleV1AgentsSearchInvalidJSON(t *testing.T) {
	ctx := context.Background()

	svc := search.NewService()
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	cache := agententry.NewMemoryCache()
	srv := newSearchTestServer(t, svc, cache, mockRules)

	req := buildToolRequest("CI11111111", map[string]any{"request": "not-valid-json{"})

	_, err := srv.handleV1AgentsSearch(ctx, req)
	require.Error(t, err)
	require.Contains(t, err.Error(), "parsing request JSON")
}

func TestHandleV1AgentsSearchMissingRequestArg(t *testing.T) {
	ctx := context.Background()

	svc := search.NewService()
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	cache := agententry.NewMemoryCache()
	srv := newSearchTestServer(t, svc, cache, mockRules)

	// No "request" argument and no structured args
	req := buildToolRequest("CI11111111", map[string]any{})

	result, err := srv.handleV1AgentsSearch(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.True(t, result.IsError)
	require.Len(t, result.Content, 1)
	text, ok := result.Content[0].(mcp.TextContent)
	require.True(t, ok)
	require.Contains(t, text.Text, "INVALID_QUERY")
}

func TestV1AgentsSearchToolSchemaIsStructured(t *testing.T) {
	tool := v1AgentsSearchTool()
	require.Equal(t, "v1_agents_search", tool.Name)
	require.Contains(t, tool.Description, "confidence")
	require.Contains(t, tool.Description, "matched tokens")

	props := tool.InputSchema.Properties
	require.Contains(t, props, "text")
	require.Contains(t, props, "skills")
	require.Contains(t, props, "tags")
	require.Contains(t, props, "limit")
	require.Contains(t, props, "minScore")
	require.Contains(t, props, "explain")
	require.NotContains(t, props, "request")
	require.NotContains(t, tool.InputSchema.Required, "text")
}

func TestHandleV1AgentsSearchInvalidQuery(t *testing.T) {
	ctx := context.Background()
	svc := search.NewService()
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	cache := agententry.NewMemoryCache()
	srv := newSearchTestServer(t, svc, cache, mockRules)

	searchReqJSON, _ := json.Marshal(search.AgentSearchRequest{Text: "и с для по and the"})
	req := buildToolRequest("CI11111111", map[string]any{"request": string(searchReqJSON)})

	result, err := srv.handleV1AgentsSearch(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.True(t, result.IsError)
	require.Len(t, result.Content, 1)
	text, ok := result.Content[0].(mcp.TextContent)
	require.True(t, ok)
	require.Contains(t, text.Text, "INVALID_QUERY")
}

func TestHandleV1AgentsSearchStructuredArgs(t *testing.T) {
	ctx := context.Background()
	svc := search.NewService()
	svc.UpsertAgent(makeEntry(
		"agent-income-verification",
		"Income Verification Agent",
		"Проверка дохода клиента",
		`{"skills":[{"id":"income_verification","description":"Проверка дохода по НДФЛ","tags":["income","documents"]}]}`,
	))
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	mockRules.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{
		makeAllowRule("agent-income-verification", "CI11111111"),
	}, nil).AnyTimes()
	cache := agententry.NewMemoryCache()
	srv := newSearchTestServer(t, svc, cache, mockRules)

	req := buildToolRequest("CI11111111", map[string]any{
		"skills":   []any{"income_verification"},
		"limit":    float64(3),
		"minScore": float64(0.2),
		"explain":  false,
	})

	result, err := srv.handleV1AgentsSearch(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.False(t, result.IsError)

	var resp search.AgentSearchResponse
	require.Len(t, result.Content, 1)
	text, ok := result.Content[0].(mcp.TextContent)
	require.True(t, ok)
	require.NoError(t, json.Unmarshal([]byte(text.Text), &resp))
	require.NotEmpty(t, resp.Items)
	require.Equal(t, "agent-income-verification", resp.Items[0].AgentID)
}

func TestHandleV1AgentsSearchIncludesReadableURI(t *testing.T) {
	ctx := context.Background()
	const clientCN = "CI11111111"

	card := `{"skills":[{"id":"income_verification","description":"Проверка дохода","tags":["income"]}]}`
	entry := makeEntry("agent-income-verification", "Income Verification", "Проверка дохода клиента", card)
	entry.Spec.AgentVersion = "0.1.0"
	entry.Spec.Protocol = "A2A"

	svc := search.NewService()
	svc.UpsertAgent(entry)

	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	mockRules.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{
		makeAllowRule("agent-income-verification", clientCN),
	}, nil).AnyTimes()

	cache := agententry.NewMemoryCache()
	require.NoError(t, cache.Upsert(ctx, "default/agent-income-verification", entry))
	srv := newSearchTestServer(t, svc, cache, mockRules)

	req := buildToolRequest(clientCN, map[string]any{
		"text":  "доход",
		"tags":  []any{"income"},
		"limit": float64(20),
	})

	result, err := srv.handleV1AgentsSearch(ctx, req)

	require.NoError(t, err)
	require.NotNil(t, result)
	require.False(t, result.IsError, "result should not be an error: %s", result.Content)
	
	text, ok := result.Content[0].(mcp.TextContent)
	require.True(t, ok, "content should be mcp.TextContent, got %T", result.Content[0])
	
	var resp search.AgentSearchResponse
	require.NoError(t, json.Unmarshal([]byte(text.Text), &resp), "text: %s", text.Text)
	require.NotEmpty(t, resp.Items, "search returned empty: %s", text.Text)
	require.Equal(t, "agent://agent-income-verification/A2A/0.1.0", resp.Items[0].URI)

	// Verify the URI is readable via resources/read
	readReq := mcp.ReadResourceRequest{}
	readReq.Params.URI = resp.Items[0].URI
	readReq.Header = http.Header{}
	readReq.Header.Set("x-agent-CN", "CN="+clientCN)
	contents, err := srv.handleReadResource(ctx, readReq)
	require.NoError(t, err)
	require.NotEmpty(t, contents)
}
