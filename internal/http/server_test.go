package httpserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/mcp"
	accessmocks "portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/accessrule/mocks"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/search"
)

func newTestServer(t *testing.T, svc *search.Service, mockRules *accessmocks.MockReader[v1alpha2.AgentEntryAccessRuleSlice]) *Server {
	t.Helper()

	return &Server{
		searchService: svc,
		agentRepo:     agententry.NewMemoryCache(),
		accessChecker: mcp.NewAccessChecker(mockRules),
		logger:        zerolog.Nop(),
	}
}

// newTestServerWithRepo как newTestServer, но позволяет передать заранее
// сконфигурированный agentRepo (с уже Upserted-агентами). Используется в тестах
// /v1/agents и /v1/agents/{name}.
func newTestServerWithRepo(
	t *testing.T,
	svc *search.Service,
	repo agententry.Reader,
	mockRules *accessmocks.MockReader[v1alpha2.AgentEntryAccessRuleSlice],
) *Server {
	t.Helper()

	return &Server{
		searchService: svc,
		agentRepo:     repo,
		accessChecker: mcp.NewAccessChecker(mockRules),
		logger:        zerolog.Nop(),
	}
}

func makeAgentEntry(agentID, name string, skills ...string) v1alpha2.AgentEntry {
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

	return v1alpha2.AgentEntry{
		ObjectMeta: metav1.ObjectMeta{Name: agentID},
		Spec: v1alpha2.AgentEntrySpec{
			Name:         name,
			AgentId:      agentID,
			AgentVersion: "1.0",
			Protocol:     "A2A",
			AgentCard:    string(b),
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

func errorCode(t *testing.T, body fmt.Stringer) string {
	t.Helper()
	var errResp map[string]any
	require.NoError(t, json.NewDecoder(strings.NewReader(body.String())).Decode(&errResp))
	errObj, ok := errResp["error"].(map[string]any)
	require.True(t, ok, "error field should be an object")
	code, ok := errObj["code"].(string)
	require.True(t, ok, "code field should be a string")
	return code
}

func TestHandleTerms_HappyPath(t *testing.T) {
	svc := search.NewService()
	svc.UpsertAgent(makeAgentEntry("credit-agent", "Credit Agent", "credit-check", "credit-history"))
	svc.UpsertAgent(makeAgentEntry("translate-agent", "Translate Agent", "translate"))

	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	srv := newTestServer(t, svc, mockRules)

	req := httptest.NewRequest(http.MethodGet, "/v1/agents/terms?q=credit", nil)
	w := httptest.NewRecorder()

	srv.handleTerms(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "application/json", w.Header().Get("Content-Type"))

	var resp search.TermsResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	require.Contains(t, resp.Skills, "credit-check")
	require.Contains(t, resp.Skills, "credit-history")
	require.NotContains(t, resp.Skills, "translate")
}

func TestHandleTerms_EmptyQuery(t *testing.T) {
	svc := search.NewService()
	svc.UpsertAgent(makeAgentEntry("agent-a", "Agent A", "skill-alpha"))
	svc.UpsertAgent(makeAgentEntry("agent-b", "Agent B", "skill-beta"))

	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	srv := newTestServer(t, svc, mockRules)

	req := httptest.NewRequest(http.MethodGet, "/v1/agents/terms", nil)
	w := httptest.NewRecorder()

	srv.handleTerms(w, req)

	require.Equal(t, http.StatusOK, w.Code)

	var resp search.TermsResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	require.Contains(t, resp.Skills, "skill-alpha")
	require.Contains(t, resp.Skills, "skill-beta")
}

func TestHandleTerms_MethodNotAllowed(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	srv := newTestServer(t, search.NewService(), mockRules)

	req := httptest.NewRequest(http.MethodPost, "/v1/agents/terms", nil)
	w := httptest.NewRecorder()

	srv.handleTerms(w, req)

	require.Equal(t, http.StatusMethodNotAllowed, w.Code)
	require.Equal(t, "METHOD_NOT_ALLOWED", errorCode(t, w.Body))
}

func TestHandleTerms_LimitCapped(t *testing.T) {
	svc := search.NewService()
	for i := 0; i < 60; i++ {
		svc.UpsertAgent(makeAgentEntry(
			fmt.Sprintf("agent-%d", i),
			fmt.Sprintf("Agent %d", i),
			fmt.Sprintf("skill-%d", i),
		))
	}

	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	srv := newTestServer(t, svc, mockRules)

	t.Run("limit=100 capped at 50", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/v1/agents/terms?limit=100", nil)
		w := httptest.NewRecorder()
		srv.handleTerms(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		var resp search.TermsResponse
		require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
		require.LessOrEqual(t, len(resp.Skills), 50)
	})

	t.Run("limit=0 defaults to 10", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/v1/agents/terms?limit=0", nil)
		w := httptest.NewRecorder()
		srv.handleTerms(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		var resp search.TermsResponse
		require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
		require.LessOrEqual(t, len(resp.Skills), 10)
	})

	t.Run("limit=-1 returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/v1/agents/terms?limit=-1", nil)
		w := httptest.NewRecorder()
		srv.handleTerms(w, req)
		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Equal(t, "INVALID_LIMIT", errorCode(t, w.Body))
	})

	t.Run("limit=abc returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/v1/agents/terms?limit=abc", nil)
		w := httptest.NewRecorder()
		srv.handleTerms(w, req)
		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Equal(t, "INVALID_LIMIT", errorCode(t, w.Body))
	})
}

func TestHandleSearch_HappyPath(t *testing.T) {
	const (
		agentID  = "translate-agent"
		clientCN = "CI11111111"
	)

	svc := search.NewService()
	svc.UpsertAgent(makeAgentEntry(agentID, "Translate Agent", "translate"))

	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	mockRules.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{
		makeAllowRule(agentID, clientCN),
	}, nil).AnyTimes()

	srv := newTestServer(t, svc, mockRules)

	body, _ := json.Marshal(search.AgentSearchRequest{Skills: []string{"translate"}})
	req := httptest.NewRequest(http.MethodPost, "/v1/agents/search", bytes.NewReader(body))
	req.Header.Set("x-agent-CN", "CN="+clientCN)

	w := httptest.NewRecorder()
	srv.handleSearch(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "application/json", w.Header().Get("Content-Type"))

	var resp search.AgentSearchResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	require.Len(t, resp.Items, 1)
	require.Equal(t, agentID, resp.Items[0].AgentID)
}

func TestHandleSearch_CNFiltering(t *testing.T) {
	const (
		allowedAgent = "allowed-agent"
		deniedAgent  = "denied-agent"
		clientCN     = "CI11111111"
	)

	svc := search.NewService()
	svc.UpsertAgent(makeAgentEntry(allowedAgent, "Allowed Agent", "translate"))
	svc.UpsertAgent(makeAgentEntry(deniedAgent, "Denied Agent", "translate"))

	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	mockRules.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{
		makeAllowRule(allowedAgent, clientCN),
	}, nil).AnyTimes()

	srv := newTestServer(t, svc, mockRules)

	body, _ := json.Marshal(search.AgentSearchRequest{Skills: []string{"translate"}})
	req := httptest.NewRequest(http.MethodPost, "/v1/agents/search", bytes.NewReader(body))
	req.Header.Set("x-agent-CN", "CN="+clientCN)

	w := httptest.NewRecorder()
	srv.handleSearch(w, req)

	require.Equal(t, http.StatusOK, w.Code)

	var resp search.AgentSearchResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))

	ids := make([]string, 0, len(resp.Items))
	for _, item := range resp.Items {
		ids = append(ids, item.AgentID)
	}

	require.Contains(t, ids, allowedAgent)
	require.NotContains(t, ids, deniedAgent)
}

func TestHandleSearch_MissingCN(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	srv := newTestServer(t, search.NewService(), mockRules)

	body, _ := json.Marshal(search.AgentSearchRequest{Skills: []string{"translate"}})
	req := httptest.NewRequest(http.MethodPost, "/v1/agents/search", bytes.NewReader(body))
	// no x-agent-CN header

	w := httptest.NewRecorder()
	srv.handleSearch(w, req)

	require.Equal(t, http.StatusUnauthorized, w.Code)
	require.Equal(t, "UNAUTHORIZED", errorCode(t, w.Body))
}

func TestHandleSearch_InvalidJSON(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	srv := newTestServer(t, search.NewService(), mockRules)

	req := httptest.NewRequest(http.MethodPost, "/v1/agents/search", strings.NewReader("not-valid-json{"))
	req.Header.Set("x-agent-CN", "CN=CI11111111")

	w := httptest.NewRecorder()
	srv.handleSearch(w, req)

	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Equal(t, "INVALID_JSON", errorCode(t, w.Body))
}

func TestHandleSearch_InvalidQuery(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	srv := newTestServer(t, search.NewService(), mockRules)

	body, _ := json.Marshal(search.AgentSearchRequest{}) // all fields empty
	req := httptest.NewRequest(http.MethodPost, "/v1/agents/search", bytes.NewReader(body))
	req.Header.Set("x-agent-CN", "CN=CI11111111")

	w := httptest.NewRecorder()
	srv.handleSearch(w, req)

	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Equal(t, "INVALID_QUERY", errorCode(t, w.Body))
}

func TestHandleSearch_MethodNotAllowed(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	srv := newTestServer(t, search.NewService(), mockRules)

	req := httptest.NewRequest(http.MethodGet, "/v1/agents/search", nil)
	w := httptest.NewRecorder()

	srv.handleSearch(w, req)

	require.Equal(t, http.StatusMethodNotAllowed, w.Code)
	require.Equal(t, "METHOD_NOT_ALLOWED", errorCode(t, w.Body))
}

// --- /v1/agents (list) ---

func TestHandleList_HappyPath(t *testing.T) {
	const clientCN = "CI11111111"

	repo := agententry.NewMemoryCache()
	_ = repo.Upsert(t.Context(), "ns/credit", makeAgentEntry("credit-agent", "Credit Agent", "credit-check"))
	_ = repo.Upsert(t.Context(), "ns/translate", makeAgentEntry("translate-agent", "Translate Agent", "translate"))

	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	mockRules.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{
		makeAllowRule("credit-agent", clientCN),
		makeAllowRule("translate-agent", clientCN),
	}, nil).AnyTimes()

	srv := newTestServerWithRepo(t, search.NewService(), repo, mockRules)

	req := httptest.NewRequest(http.MethodGet, "/v1/agents", nil)
	req.Header.Set("x-agent-CN", "CN="+clientCN)
	w := httptest.NewRecorder()
	srv.handleList(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "application/json", w.Header().Get("Content-Type"))

	var got []json.RawMessage
	require.NoError(t, json.NewDecoder(w.Body).Decode(&got))
	require.Len(t, got, 2)
}

func TestHandleList_CNFiltering(t *testing.T) {
	const (
		allowedAgent = "allowed-agent"
		deniedAgent  = "denied-agent"
		clientCN     = "CI11111111"
	)

	repo := agententry.NewMemoryCache()
	_ = repo.Upsert(t.Context(), "ns/allowed", makeAgentEntry(allowedAgent, "Allowed", "translate"))
	_ = repo.Upsert(t.Context(), "ns/denied", makeAgentEntry(deniedAgent, "Denied", "translate"))

	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	mockRules.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{
		makeAllowRule(allowedAgent, clientCN),
	}, nil).AnyTimes()

	srv := newTestServerWithRepo(t, search.NewService(), repo, mockRules)

	req := httptest.NewRequest(http.MethodGet, "/v1/agents", nil)
	req.Header.Set("x-agent-CN", "CN="+clientCN)
	w := httptest.NewRecorder()
	srv.handleList(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	var got []json.RawMessage
	require.NoError(t, json.NewDecoder(w.Body).Decode(&got))
	require.Len(t, got, 1, "denied agent must be filtered out")
}

func TestHandleList_RequiresCN(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)

	srv := newTestServerWithRepo(t, search.NewService(), agententry.NewMemoryCache(), mockRules)

	req := httptest.NewRequest(http.MethodGet, "/v1/agents", nil)
	w := httptest.NewRecorder()
	srv.handleList(w, req)

	require.Equal(t, http.StatusUnauthorized, w.Code)
	require.Equal(t, "UNAUTHORIZED", errorCode(t, w.Body))
}

func TestHandleList_MethodNotAllowed(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)

	srv := newTestServerWithRepo(t, search.NewService(), agententry.NewMemoryCache(), mockRules)

	req := httptest.NewRequest(http.MethodPost, "/v1/agents", nil)
	w := httptest.NewRecorder()
	srv.handleList(w, req)

	require.Equal(t, http.StatusMethodNotAllowed, w.Code)
	require.Equal(t, "METHOD_NOT_ALLOWED", errorCode(t, w.Body))
}

// --- /v1/agents/{name} (get) ---

func TestHandleGet_HappyPath(t *testing.T) {
	const clientCN = "CI11111111"

	repo := agententry.NewMemoryCache()
	_ = repo.Upsert(t.Context(), "ns/credit", makeAgentEntry("credit-agent", "Credit Agent", "credit-check"))

	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	mockRules.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{
		makeAllowRule("credit-agent", clientCN),
	}, nil).AnyTimes()

	srv := newTestServerWithRepo(t, search.NewService(), repo, mockRules)

	req := httptest.NewRequest(http.MethodGet, "/v1/agents/credit-agent", nil)
	req.Header.Set("x-agent-CN", "CN="+clientCN)
	w := httptest.NewRecorder()
	srv.handleGet(w, req)

	require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
	var got map[string]any
	require.NoError(t, json.NewDecoder(w.Body).Decode(&got))
	skills, ok := got["skills"].([]any)
	require.True(t, ok, "agentCard JSON should expose skills array, got: %v", got)
	require.Len(t, skills, 1)
}

func TestHandleGet_MissingAgentReturns404(t *testing.T) {
	const clientCN = "CI11111111"

	repo := agententry.NewMemoryCache()

	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	mockRules.EXPECT().List(gomock.Any()).Return(nil, nil).AnyTimes()

	srv := newTestServerWithRepo(t, search.NewService(), repo, mockRules)

	req := httptest.NewRequest(http.MethodGet, "/v1/agents/nope", nil)
	req.Header.Set("x-agent-CN", "CN="+clientCN)
	w := httptest.NewRecorder()
	srv.handleGet(w, req)

	require.Equal(t, http.StatusNotFound, w.Code)
	require.Equal(t, "NOT_FOUND", errorCode(t, w.Body))
}

func TestHandleGet_DeniedReturns404(t *testing.T) {
	// Денайл не должен раскрывать существование агента — отдаём такой же 404,
	// как для отсутствующего агента.
	const clientCN = "CI-NOPE"

	repo := agententry.NewMemoryCache()
	_ = repo.Upsert(t.Context(), "ns/secret", makeAgentEntry("secret-agent", "Secret", "translate"))

	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	mockRules.EXPECT().List(gomock.Any()).Return(nil, nil).AnyTimes() // никаких разрешений

	srv := newTestServerWithRepo(t, search.NewService(), repo, mockRules)

	req := httptest.NewRequest(http.MethodGet, "/v1/agents/secret-agent", nil)
	req.Header.Set("x-agent-CN", "CN="+clientCN)
	w := httptest.NewRecorder()
	srv.handleGet(w, req)

	require.Equal(t, http.StatusNotFound, w.Code)
	require.Equal(t, "NOT_FOUND", errorCode(t, w.Body))
}

func TestHandleGet_RequiresCN(t *testing.T) {
	repo := agententry.NewMemoryCache()
	_ = repo.Upsert(t.Context(), "ns/credit", makeAgentEntry("credit-agent", "Credit", "credit-check"))

	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)

	srv := newTestServerWithRepo(t, search.NewService(), repo, mockRules)

	req := httptest.NewRequest(http.MethodGet, "/v1/agents/credit-agent", nil)
	w := httptest.NewRecorder()
	srv.handleGet(w, req)

	require.Equal(t, http.StatusUnauthorized, w.Code)
	require.Equal(t, "UNAUTHORIZED", errorCode(t, w.Body))
}

func TestHandleGet_RejectsTrailingSegments(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)

	srv := newTestServerWithRepo(t, search.NewService(), agententry.NewMemoryCache(), mockRules)

	req := httptest.NewRequest(http.MethodGet, "/v1/agents/foo/bar", nil)
	req.Header.Set("x-agent-CN", "CN=CI-OK")
	w := httptest.NewRecorder()
	srv.handleGet(w, req)

	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Equal(t, "INVALID_NAME", errorCode(t, w.Body))
}

func TestHandleSearch_MinScoreReturnsEmptyItems(t *testing.T) {
	const clientCN = "CI11111111"
	svc := search.NewService()
	svc.UpsertAgent(makeAgentEntry("agent-doc", "Docs", "document_check"))
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	mockRules.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{
		makeAllowRule("agent-doc", clientCN),
	}, nil).AnyTimes()
	srv := newTestServer(t, svc, mockRules)

	body, _ := json.Marshal(search.AgentSearchRequest{Text: "document", MinScore: 0.95})
	req := httptest.NewRequest(http.MethodPost, "/v1/agents/search", bytes.NewReader(body))
	req.Header.Set("x-agent-CN", "CN="+clientCN)
	w := httptest.NewRecorder()
	srv.handleSearch(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	var resp search.AgentSearchResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	require.Empty(t, resp.Items)
}

func TestHandleSearch_InvalidQueryReturnsBadRequest(t *testing.T) {
	const clientCN = "CI11111111"
	svc := search.NewService()
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	srv := newTestServer(t, svc, mockRules)

	body, _ := json.Marshal(search.AgentSearchRequest{Text: "и с для по and the"})
	req := httptest.NewRequest(http.MethodPost, "/v1/agents/search", bytes.NewReader(body))
	req.Header.Set("x-agent-CN", "CN="+clientCN)
	w := httptest.NewRecorder()
	srv.handleSearch(w, req)

	require.Equal(t, http.StatusBadRequest, w.Code)
	var errResp map[string]string
	require.NoError(t, json.NewDecoder(w.Body).Decode(&errResp))
	require.Equal(t, "INVALID_QUERY", errResp["code"])
	require.Contains(t, errResp["message"], "stop words")
}

func TestHandleSearch_OldClientCanDecodeSupersetResponse(t *testing.T) {
	const clientCN = "CI11111111"
	svc := search.NewService()
	svc.UpsertAgent(makeAgentEntry("agent-kyc", "KYC Agent", "kyc_aml_check"))
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	mockRules.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{
		makeAllowRule("agent-kyc", clientCN),
	}, nil).AnyTimes()
	srv := newTestServer(t, svc, mockRules)

	body, _ := json.Marshal(search.AgentSearchRequest{Text: "kyc", Explain: true, MinScore: 0.05})
	req := httptest.NewRequest(http.MethodPost, "/v1/agents/search", bytes.NewReader(body))
	req.Header.Set("x-agent-CN", "CN="+clientCN)
	w := httptest.NewRecorder()
	srv.handleSearch(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	type oldItem struct {
		AgentID     string   `json:"agentId"`
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Endpoint    string   `json:"endpoint"`
		Score       int      `json:"score"`
		Skill       string   `json:"skill"`
		Matched     []string `json:"matched"`
	}
	type oldResponse struct {
		Items []oldItem `json:"items"`
	}
	var decoded oldResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&decoded))
	require.Len(t, decoded.Items, 1)
	require.Equal(t, "agent-kyc", decoded.Items[0].AgentID)
	require.Equal(t, "kyc_aml_check", decoded.Items[0].Skill)
}

func TestHandleSearch_ExplainDoesNotLeakHiddenAgentDiagnostics(t *testing.T) {
	const clientCN = "CI11111111"
	svc := search.NewService()
	svc.UpsertAgent(makeAgentEntry("agent-visible", "Visible Agent", "visible_check"))
	svc.UpsertAgent(makeAgentEntry("agent-hidden", "Hidden Agent", "hidden_secret"))
	ctrl := gomock.NewController(t)
	mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
	mockRules.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{
		makeAllowRule("agent-visible", clientCN),
	}, nil).AnyTimes()
	srv := newTestServer(t, svc, mockRules)

	body, _ := json.Marshal(search.AgentSearchRequest{Text: "visible hidden_secret", Explain: true, Limit: 5, MinScore: 0.05})
	req := httptest.NewRequest(http.MethodPost, "/v1/agents/search", bytes.NewReader(body))
	req.Header.Set("x-agent-CN", "CN="+clientCN)
	w := httptest.NewRecorder()
	srv.handleSearch(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	var resp search.AgentSearchResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	require.Len(t, resp.Items, 1)
	require.Equal(t, "agent-visible", resp.Items[0].AgentID)

	encodedItems, _ := json.Marshal(resp.Items)
	require.NotContains(t, string(encodedItems), "agent-hidden")
	require.NotContains(t, string(encodedItems), "hidden_secret")
}
