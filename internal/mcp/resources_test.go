package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	rulemocks "portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/accessrule/mocks"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
	agentmocks "portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry/mocks"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/pkg/threadsafe"
)

// ===== Unit tests: extractClientCN =====

func TestExtractClientCN(t *testing.T) {
	tests := []struct {
		name    string
		header  string
		want    string
		wantErr bool
	}{
		{"полный DN", "CN=CI11111111,O=TestOrg,L=City,ST=State,C=US", "CI11111111", false},
		{"только CN", "CN=CI11111111", "CI11111111", false},
		{"CN не первый", "O=TestOrg,CN=CI11111111,L=City", "CI11111111", false},
		{"составной CN", "CN=CI33333333,CI00000110,O=TestOrg", "CI33333333,CI00000110", false},
		{"составной CN", "CN=CI33333333-CI00000110,O=TestOrg", "CI33333333-CI00000110", false},
		{"без CN= — ошибка", "CI11111111,O=TestOrg", "", true},
		{"пустая строка — ошибка", "", "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := extractClientCN(tc.header)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

// ===== Unit tests: parseAgentURI =====

func TestParseAgentURI(t *testing.T) {
	tests := []struct {
		name    string
		uri     string
		want    agententry.EntryKey
		wantErr bool
	}{
		{
			name: "валидный URI",
			uri:  "agent://CI11111555/A2A/1.0.0",
			want: agententry.EntryKey{AgentId: "CI11111555", Protocol: "A2A", Version: "1.0.0"},
		},
		{
			name:    "неверная схема http://",
			uri:     "http://CI11111555/A2A/1.0.0",
			wantErr: true,
		},
		{
			name:    "нет схемы",
			uri:     "CI11111555/A2A/1.0.0",
			wantErr: true,
		},
		{
			name:    "неполный путь — только два сегмента",
			uri:     "agent://CI11111555/A2A",
			wantErr: true,
		},
		{
			name:    "пустой agentId",
			uri:     "agent:///A2A/1.0.0",
			wantErr: true,
		},
		{
			name:    "пустой protocol",
			uri:     "agent://CI11111555//1.0.0",
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseAgentURI(tc.uri)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

// ===== Вспомогательные типы и функции для handler-тестов =====

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// newTestServer создаёт MCP test-сервер, инициализирует сессию и возвращает URL и session ID.
func newTestServer(t *testing.T, srv *Server) (url, sessionID string) {
	t.Helper()

	ms := mcpserver.NewMCPServer("test", "1.0", mcpserver.WithHooks(&mcpserver.Hooks{}))
	srv.registerInitializedHooks(ms)
	registerResources(srv, ms)

	ts := mcpserver.NewTestStreamableHTTPServer(ms)
	t.Cleanup(ts.Close)

	initBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": mcp.LATEST_PROTOCOL_VERSION,
			"clientInfo":      map[string]any{"name": "test", "version": "1.0"},
		},
	})
	req, _ := http.NewRequest(http.MethodPost, ts.URL, bytes.NewBuffer(initBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	io.Copy(io.Discard, resp.Body) //nolint:errcheck
	resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	sessionID = resp.Header.Get(mcpserver.HeaderKeySessionID)
	require.NotEmpty(t, sessionID)

	initNotif, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})
	req, _ = http.NewRequest(http.MethodPost, ts.URL, bytes.NewBuffer(initNotif))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(mcpserver.HeaderKeySessionID, sessionID)
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	io.Copy(io.Discard, resp.Body) //nolint:errcheck
	resp.Body.Close()
	require.Equal(t, http.StatusAccepted, resp.StatusCode)

	return ts.URL, sessionID
}

// sendRPC отправляет JSON-RPC запрос с дополнительными заголовками и возвращает разобранный ответ.
func sendRPC(t *testing.T, url, sessionID string, body any, extraHeaders map[string]string) rpcResponse {
	t.Helper()

	jsonBody, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	if sessionID != "" {
		req.Header.Set(mcpserver.HeaderKeySessionID, sessionID)
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	var rpcResp rpcResponse
	require.NoError(t, json.Unmarshal(bodyBytes, &rpcResp), "тело ответа: %s", string(bodyBytes))
	return rpcResp
}

// ===== Тесты: read handler =====

func TestReadHandler(t *testing.T) {
	const (
		agentID   = "CI11111555"
		protocol  = "A2A"
		version   = "1.0.0"
		clientCN  = "CI11111111"
		clientDN  = "CN=CI11111111,O=TestOrg"
		agentCard = `{"name":"test-agent","version":"1.0.0"}`
		validURI  = "agent://CI11111555/A2A/1.0.0"
	)

	ruleAllow := v1alpha2.AgentEntryAccessRuleSlice{
		Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
			Rules: []v1alpha2.AccessRule{
				{AgentEntry: v1alpha2.AccessRuleAgentEntry{AgentId: agentID}, AccessList: []string{clientCN}},
			},
		},
	}
	ruleDeny := v1alpha2.AgentEntryAccessRuleSlice{
		Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
			Rules: []v1alpha2.AccessRule{
				{AgentEntry: v1alpha2.AccessRuleAgentEntry{AgentId: agentID}, AccessList: []string{"other-client"}},
			},
		},
	}

	entryFound := v1alpha2.AgentEntry{
		Spec: v1alpha2.AgentEntrySpec{
			AgentId: agentID, Protocol: protocol, AgentVersion: version, AgentCard: agentCard,
		},
	}

	readReq := func(uri string) map[string]any {
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      2,
			"method":  "resources/read",
			"params":  map[string]any{"uri": uri},
		}
	}

	tests := []struct {
		name        string
		uri         string
		cnHeader    string
		setupAgents func(*agentmocks.MockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry])
		setupRules  func(*rulemocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice])
		wantErr     bool
		checkResult func(*testing.T, json.RawMessage)
	}{
		{
			name:     "успех: возвращает agentCard as-is",
			uri:      validURI,
			cnHeader: clientDN,
			setupAgents: func(m *agentmocks.MockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry]) {
				m.EXPECT().Get(gomock.Any(), agententry.EntryKey{AgentId: agentID, Protocol: protocol, Version: version}).
					Return(entryFound, true, nil)
			},
			setupRules: func(m *rulemocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice]) {
				m.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{ruleAllow}, nil)
			},
			checkResult: func(t *testing.T, raw json.RawMessage) {
				var res struct {
					Contents []struct {
						URI      string `json:"uri"`
						MIMEType string `json:"mimeType"`
						Text     string `json:"text"`
					} `json:"contents"`
				}
				require.NoError(t, json.Unmarshal(raw, &res))
				require.Len(t, res.Contents, 1)
				require.Equal(t, validURI, res.Contents[0].URI)
				require.Equal(t, agentCard, res.Contents[0].Text)
				require.Equal(t, "application/json", res.Contents[0].MIMEType)
			},
		},
		{
			name:        "доступ запрещён: ошибка без раскрытия причины",
			uri:         validURI,
			cnHeader:    clientDN,
			setupAgents: func(m *agentmocks.MockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry]) {},
			setupRules: func(m *rulemocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice]) {
				m.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{ruleDeny}, nil)
			},
			wantErr: true,
		},
		{
			name:        "невалидный URI",
			uri:         "http://not-agent-uri",
			cnHeader:    clientDN,
			setupAgents: func(m *agentmocks.MockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry]) {},
			setupRules:  func(m *rulemocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice]) {},
			wantErr:     true,
		},
		{
			name:     "карточка не найдена (Get вернул not found)",
			uri:      validURI,
			cnHeader: clientDN,
			setupAgents: func(m *agentmocks.MockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry]) {
				m.EXPECT().Get(gomock.Any(), gomock.Any()).Return(v1alpha2.AgentEntry{}, false, nil)
			},
			setupRules: func(m *rulemocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice]) {
				m.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{ruleAllow}, nil)
			},
			wantErr: true,
		},
		{
			name:        "пустой x-agent-CN: ошибка без обращения в репозиторий",
			uri:         validURI,
			cnHeader:    "",
			setupAgents: func(m *agentmocks.MockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry]) {},
			setupRules:  func(m *rulemocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice]) {},
			wantErr:     true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockAgents := agentmocks.NewMockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry](ctrl)
			mockRules := rulemocks.NewMockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice](ctrl)
			tc.setupAgents(mockAgents)
			tc.setupRules(mockRules)

			srv := &Server{
				agentsReader:        mockAgents,
				accessChecker:       NewAccessChecker(mockRules),
				logger:              zerolog.Nop(),
				initializedSessions: threadsafe.NewMap[string, struct{}](),
			}
			url, sessionID := newTestServer(t, srv)

			headers := map[string]string{}
			if tc.cnHeader != "" {
				headers["x-agent-CN"] = tc.cnHeader
			}

			resp := sendRPC(t, url, sessionID, readReq(tc.uri), headers)

			if tc.wantErr {
				require.NotNil(t, resp.Error, "ожидалась ошибка в ответе")
				return
			}
			require.Nil(t, resp.Error)
			tc.checkResult(t, resp.Result)
		})
	}
}

// ===== Тесты: list hook =====

func TestListHandler(t *testing.T) {
	const (
		clientCN = "CI11111111"
		clientDN = "CN=CI11111111,O=TestOrg"
	)

	entry1 := v1alpha2.AgentEntry{
		Spec: v1alpha2.AgentEntrySpec{Name: "agent-1", AgentId: "agent-1", Protocol: "A2A", AgentVersion: "1.0.0"},
	}
	entry2 := v1alpha2.AgentEntry{
		Spec: v1alpha2.AgentEntrySpec{Name: "agent-2", AgentId: "agent-2", Protocol: "A2A", AgentVersion: "2.0.0"},
	}

	ruleForBoth := v1alpha2.AgentEntryAccessRuleSlice{
		Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
			Rules: []v1alpha2.AccessRule{
				{AgentEntry: v1alpha2.AccessRuleAgentEntry{AgentId: "agent-1"}, AccessList: []string{clientCN}},
				{AgentEntry: v1alpha2.AccessRuleAgentEntry{AgentId: "agent-2"}, AccessList: []string{clientCN}},
			},
		},
	}
	ruleForFirstOnly := v1alpha2.AgentEntryAccessRuleSlice{
		Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
			Rules: []v1alpha2.AccessRule{
				{AgentEntry: v1alpha2.AccessRuleAgentEntry{AgentId: "agent-1"}, AccessList: []string{clientCN}},
			},
		},
	}

	listReq := map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "resources/list",
		"params":  map[string]any{},
	}

	tests := []struct {
		name        string
		cnHeader    string
		setupAgents func(*agentmocks.MockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry])
		setupRules  func(*rulemocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice])
		wantURIs    []string
	}{
		{
			name:     "все карточки доступны: возвращает все URI",
			cnHeader: clientDN,
			setupAgents: func(m *agentmocks.MockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry]) {
				m.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntry{entry1, entry2}, nil)
			},
			setupRules: func(m *rulemocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice]) {
				m.EXPECT().List(gomock.Any()).Times(2).Return([]v1alpha2.AgentEntryAccessRuleSlice{ruleForBoth}, nil)
			},
			wantURIs: []string{"agent://agent-1/A2A/1.0.0", "agent://agent-2/A2A/2.0.0"},
		},
		{
			name:     "часть недоступна: только разрешённые",
			cnHeader: clientDN,
			setupAgents: func(m *agentmocks.MockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry]) {
				m.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntry{entry1, entry2}, nil)
			},
			setupRules: func(m *rulemocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice]) {
				m.EXPECT().List(gomock.Any()).Times(2).Return([]v1alpha2.AgentEntryAccessRuleSlice{ruleForFirstOnly}, nil)
			},
			wantURIs: []string{"agent://agent-1/A2A/1.0.0"},
		},
		{
			name:        "пустой x-agent-CN: список пуст без обращения в репозиторий",
			cnHeader:    "",
			setupAgents: func(m *agentmocks.MockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry]) {},
			setupRules:  func(m *rulemocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice]) {},
			wantURIs:    []string{},
		},
		{
			name:     "agents.List вернул ошибку: пустой список без ошибки протокола",
			cnHeader: clientDN,
			setupAgents: func(m *agentmocks.MockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry]) {
				m.EXPECT().List(gomock.Any()).Return(nil, errors.New("хранилище недоступно"))
			},
			setupRules: func(m *rulemocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice]) {},
			wantURIs:   []string{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockAgents := agentmocks.NewMockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry](ctrl)
			mockRules := rulemocks.NewMockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice](ctrl)
			tc.setupAgents(mockAgents)
			tc.setupRules(mockRules)

			srv := &Server{
				agentsReader:        mockAgents,
				accessChecker:       NewAccessChecker(mockRules),
				logger:              zerolog.Nop(),
				initializedSessions: threadsafe.NewMap[string, struct{}](),
			}
			url, sessionID := newTestServer(t, srv)

			headers := map[string]string{}
			if tc.cnHeader != "" {
				headers["x-agent-CN"] = tc.cnHeader
			}

			resp := sendRPC(t, url, sessionID, listReq, headers)
			require.Nil(t, resp.Error, "ожидался успешный ответ")

			var result struct {
				Resources []struct {
					URI string `json:"uri"`
				} `json:"resources"`
			}
			require.NoError(t, json.Unmarshal(resp.Result, &result))

			gotURIs := make([]string, 0, len(result.Resources))
			for _, r := range result.Resources {
				gotURIs = append(gotURIs, r.URI)
			}
			require.ElementsMatch(t, tc.wantURIs, gotURIs)
		})
	}
}

// ===== Tests: initialized handshake enforcement =====

func TestSessionNotInitialized_RejectsRequest(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockAgents := agentmocks.NewMockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry](ctrl)
	mockRules := rulemocks.NewMockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice](ctrl)

	srv := &Server{
		agentsReader:        mockAgents,
		accessChecker:       NewAccessChecker(mockRules),
		logger:              zerolog.Nop(),
		initializedSessions: threadsafe.NewMap[string, struct{}](),
	}

	ms := mcpserver.NewMCPServer("test", "1.0", mcpserver.WithHooks(&mcpserver.Hooks{}))
	srv.registerInitializedHooks(ms)
	registerResources(srv, ms)

	ts := mcpserver.NewTestStreamableHTTPServer(ms)
	t.Cleanup(ts.Close)

	initBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": mcp.LATEST_PROTOCOL_VERSION,
			"clientInfo":      map[string]any{"name": "test", "version": "1.0"},
		},
	})
	req, _ := http.NewRequest(http.MethodPost, ts.URL, bytes.NewBuffer(initBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	sessionID := resp.Header.Get(mcpserver.HeaderKeySessionID)
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	require.NotEmpty(t, sessionID)

	listBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "resources/list",
		"params":  map[string]any{},
	})
	req, _ = http.NewRequest(http.MethodPost, ts.URL, bytes.NewBuffer(listBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(mcpserver.HeaderKeySessionID, sessionID)
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	var rpcResp rpcResponse
	bodyBytes, _ := io.ReadAll(resp.Body)
	require.NoError(t, json.Unmarshal(bodyBytes, &rpcResp))
	require.NotNil(t, rpcResp.Error, "expected error before initialized")
}

func TestSessionInitialized_AllowsRequest(t *testing.T) {
	const (
		clientCN = "CI11111111"
		clientDN = "CN=CI11111111,O=TestOrg"
	)

	entry1 := v1alpha2.AgentEntry{
		Spec: v1alpha2.AgentEntrySpec{Name: "agent-1", AgentId: "agent-1", Protocol: "A2A", AgentVersion: "1.0.0"},
	}
	ruleForAgent := v1alpha2.AgentEntryAccessRuleSlice{
		Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
			Rules: []v1alpha2.AccessRule{
				{AgentEntry: v1alpha2.AccessRuleAgentEntry{AgentId: "agent-1"}, AccessList: []string{clientCN}},
			},
		},
	}

	ctrl := gomock.NewController(t)
	mockAgents := agentmocks.NewMockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry](ctrl)
	mockRules := rulemocks.NewMockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice](ctrl)

	srv := &Server{
		agentsReader:        mockAgents,
		accessChecker:       NewAccessChecker(mockRules),
		logger:              zerolog.Nop(),
		initializedSessions: threadsafe.NewMap[string, struct{}](),
	}

	ms := mcpserver.NewMCPServer("test", "1.0", mcpserver.WithHooks(&mcpserver.Hooks{}))
	srv.registerInitializedHooks(ms)
	registerResources(srv, ms)

	ts := mcpserver.NewTestStreamableHTTPServer(ms)
	t.Cleanup(ts.Close)

	initBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": mcp.LATEST_PROTOCOL_VERSION,
			"clientInfo":      map[string]any{"name": "test", "version": "1.0"},
		},
	})
	req, _ := http.NewRequest(http.MethodPost, ts.URL, bytes.NewBuffer(initBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	sessionID := resp.Header.Get(mcpserver.HeaderKeySessionID)
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	require.NotEmpty(t, sessionID)

	initNotif, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})
	req, _ = http.NewRequest(http.MethodPost, ts.URL, bytes.NewBuffer(initNotif))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(mcpserver.HeaderKeySessionID, sessionID)
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	require.Equal(t, http.StatusAccepted, resp.StatusCode)

	mockAgents.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntry{entry1}, nil)
	mockRules.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{ruleForAgent}, nil)

	listBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "resources/list",
		"params":  map[string]any{},
	})
	req, _ = http.NewRequest(http.MethodPost, ts.URL, bytes.NewBuffer(listBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(mcpserver.HeaderKeySessionID, sessionID)
	req.Header.Set("x-agent-CN", clientDN)
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	var rpcResp rpcResponse
	bodyBytes, _ := io.ReadAll(resp.Body)
	require.NoError(t, json.Unmarshal(bodyBytes, &rpcResp))
	require.Nil(t, rpcResp.Error, "request after initialized must succeed: %s", string(bodyBytes))
}
