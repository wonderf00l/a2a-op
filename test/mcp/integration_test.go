// Интеграционные тесты MCP сервера.
// Поднимают реальный HTTP сервер с реальными in-memory репозиториями,
// симулируют работу reconciler через прямые вызовы Upsert/Delete
// и проверяют корректность ответов JSON-RPC.
package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	internalmcp "portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/mcp"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/accessrule"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/search"
)

// ──────────────────────────────────────────────
// Вспомогательные типы
// ──────────────────────────────────────────────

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

// ──────────────────────────────────────────────
// Инфраструктура тестового сервера
// ──────────────────────────────────────────────

// freeAddr возвращает свободный адрес 127.0.0.1:PORT.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())
	return addr
}

// startTestServer поднимает MCP сервер на свободном порту.
// Регистрирует Cleanup для graceful shutdown.
// Возвращает базовый URL сервера (без пути).
func startTestServer(t *testing.T, agents *agententry.MemoryCache, rules *accessrule.MemoryCache) string {
	t.Helper()

	addr := freeAddr(t)
	srv := internalmcp.NewServer(agents, rules, search.NewService(), addr, zerolog.Nop())

	require.NoError(t, srv.Start(context.Background()))

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})

	return "http://" + addr
}

// initSession инициализирует MCP сессию и возвращает Mcp-Session-Id.
func initSession(t *testing.T, baseURL string) string {
	t.Helper()

	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "integration-test", "version": "1.0"},
		},
	})

	req, _ := http.NewRequest(http.MethodPost, baseURL, bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	io.Copy(io.Discard, resp.Body) //nolint:errcheck
	resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	sessionID := resp.Header.Get("Mcp-Session-Id")
	require.NotEmpty(t, sessionID, "Mcp-Session-Id не получен от сервера")

	initNotif, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})
	req, _ = http.NewRequest(http.MethodPost, baseURL, bytes.NewBuffer(initNotif))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Mcp-Session-Id", sessionID)
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	require.Equal(t, http.StatusAccepted, resp.StatusCode)

	return sessionID
}

// sendInitialized отправляет notifications/initialized для подтверждённой сессии.
func sendInitialized(t *testing.T, baseURL, sessionID string) {
	t.Helper()
	initNotif, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})
	req, _ := http.NewRequest(http.MethodPost, baseURL, bytes.NewBuffer(initNotif))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Mcp-Session-Id", sessionID)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	io.Copy(io.Discard, resp.Body) //nolint:errcheck
	resp.Body.Close()
	require.Equal(t, http.StatusAccepted, resp.StatusCode)
}

// sendRPC отправляет JSON-RPC запрос к MCP серверу.
// cnHeader — значение заголовка x-agent-CN; пустая строка — заголовок не передаётся.
func sendRPC(t *testing.T, baseURL, sessionID string, body any, cnHeader string) rpcResponse {
	t.Helper()

	jsonBody, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, baseURL, bytes.NewBuffer(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	if cnHeader != "" {
		req.Header.Set("x-agent-CN", cnHeader)
	}

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)
	var rpcResp rpcResponse
	require.NoError(t, json.Unmarshal(raw, &rpcResp), "тело ответа: %s", string(raw))

	return rpcResp
}

// listURIs отправляет resources/list и возвращает URIs доступных агентов.
func listURIs(t *testing.T, baseURL, sessionID, cnHeader string) []string {
	t.Helper()

	resp := sendRPC(t, baseURL, sessionID, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "resources/list",
		"params":  map[string]any{},
	}, cnHeader)
	require.Nil(t, resp.Error, "resources/list вернул ошибку: %+v", resp.Error)

	var result struct {
		Resources []struct {
			URI string `json:"uri"`
		} `json:"resources"`
	}
	require.NoError(t, json.Unmarshal(resp.Result, &result))

	uris := make([]string, 0, len(result.Resources))
	for _, r := range result.Resources {
		uris = append(uris, r.URI)
	}
	return uris
}

// readAgentCard отправляет resources/read и при успехе возвращает текст карточки.
func readAgentCard(t *testing.T, baseURL, sessionID, uri, cnHeader string) (string, *rpcError) {
	t.Helper()

	resp := sendRPC(t, baseURL, sessionID, map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "resources/read",
		"params":  map[string]any{"uri": uri},
	}, cnHeader)

	if resp.Error != nil {
		return "", resp.Error
	}

	var result struct {
		Contents []struct {
			Text string `json:"text"`
		} `json:"contents"`
	}
	require.NoError(t, json.Unmarshal(resp.Result, &result))
	require.Len(t, result.Contents, 1)

	return result.Contents[0].Text, nil
}

// ──────────────────────────────────────────────
// Билдеры тестовых данных
// ──────────────────────────────────────────────

func makeAgent(agentId, protocol, version, agentCard string) v1alpha2.AgentEntry {
	return v1alpha2.AgentEntry{
		Spec: v1alpha2.AgentEntrySpec{
			Name:         agentId,
			AgentId:      agentId,
			AgentVersion: version,
			Protocol:     protocol,
			Transport:    v1alpha2.AgentEntryTransport{Type: "REST", Host: agentId, Port: 8080},
			AgentCard:    agentCard,
		},
	}
}

type ruleEntry struct {
	agentId    string
	accessList []string
}

func makeRuleSlice(rules ...ruleEntry) v1alpha2.AgentEntryAccessRuleSlice {
	accessRules := make([]v1alpha2.AccessRule, 0, len(rules))
	for _, r := range rules {
		accessRules = append(accessRules, v1alpha2.AccessRule{
			AgentEntry: v1alpha2.AccessRuleAgentEntry{AgentId: r.agentId},
			AccessList: r.accessList,
		})
	}
	return v1alpha2.AgentEntryAccessRuleSlice{
		Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{Rules: accessRules},
	}
}

// ──────────────────────────────────────────────
// Тест 1: жизненный цикл AgentEntry
// ──────────────────────────────────────────────

// TestMCPIntegration_AgentEntryLifecycle проверяет, что добавление,
// обновление и удаление AgentEntry немедленно отражаются в кеше
// и доступны через resources/list и resources/read.
func TestMCPIntegration_AgentEntryLifecycle(t *testing.T) {
	ctx := t.Context()

	agents := agententry.NewMemoryCache()
	rules := accessrule.NewMemoryCache()

	baseURL := startTestServer(t, agents, rules)
	session := initSession(t, baseURL)

	const (
		agentId  = "weather-agent-demo"
		protocol = "A2A"
		version  = "v1"
		clientDN = "CN=CI11111111,O=TestOrg"
		agentURI = "agent://weather-agent-demo/A2A/v1"
	)

	// Правило создаём заранее — до AgentEntry, чтобы list сразу работал после появления агента.
	require.NoError(t, rules.Upsert(ctx, "a2a-server/weather-rules",
		makeRuleSlice(ruleEntry{agentId, []string{"CI11111111"}})))

	t.Run("list пуст — правила есть, агента нет", func(t *testing.T) {
		uris := listURIs(t, baseURL, session, clientDN)
		require.Empty(t, uris)
	})

	t.Run("add agent → появляется в list", func(t *testing.T) {
		require.NoError(t, agents.Upsert(ctx, "a2a-server/weather-agent",
			makeAgent(agentId, protocol, version, `{"skills":["get_weather","get_forecast"],"version":"1.0"}`)))

		uris := listURIs(t, baseURL, session, clientDN)
		require.ElementsMatch(t, []string{agentURI}, uris)
	})

	t.Run("read → возвращает agentCard v1.0", func(t *testing.T) {
		card, rpcErr := readAgentCard(t, baseURL, session, agentURI, clientDN)
		require.Nil(t, rpcErr)
		require.JSONEq(t, `{"skills":["get_weather","get_forecast"],"version":"1.0"}`, card)
	})

	t.Run("update agent → read возвращает обновлённую карточку", func(t *testing.T) {
		require.NoError(t, agents.Upsert(ctx, "a2a-server/weather-agent",
			makeAgent(agentId, protocol, version, `{"skills":["get_weather","get_forecast","get_alerts"],"version":"1.1"}`)))

		card, rpcErr := readAgentCard(t, baseURL, session, agentURI, clientDN)
		require.Nil(t, rpcErr)
		require.JSONEq(t, `{"skills":["get_weather","get_forecast","get_alerts"],"version":"1.1"}`, card)
	})

	t.Run("delete agent → list пуст, read denied", func(t *testing.T) {
		require.NoError(t, agents.Delete(ctx, "a2a-server/weather-agent"))

		uris := listURIs(t, baseURL, session, clientDN)
		require.Empty(t, uris)

		_, rpcErr := readAgentCard(t, baseURL, session, agentURI, clientDN)
		require.NotNil(t, rpcErr, "ожидалась ошибка после удаления агента")
	})
}

// ──────────────────────────────────────────────
// Тест 2: жизненный цикл AccessRuleSlice
// ──────────────────────────────────────────────

// TestMCPIntegration_AccessRuleSliceLifecycle проверяет, что добавление,
// изменение и удаление правил доступа немедленно влияют на видимость агентов.
func TestMCPIntegration_AccessRuleSliceLifecycle(t *testing.T) {
	ctx := t.Context()

	agents := agententry.NewMemoryCache()
	rules := accessrule.NewMemoryCache()

	baseURL := startTestServer(t, agents, rules)
	session := initSession(t, baseURL)

	const (
		clientDN = "CN=CI11111111,O=TestOrg"
		alphaURI = "agent://agent-alpha-demo/A2A/v1"
		betaURI  = "agent://agent-beta-demo/A2A/v1"
	)

	// Оба агента добавлены в кеш, правил ещё нет.
	require.NoError(t, agents.Upsert(ctx, "a2a-server/agent-alpha",
		makeAgent("agent-alpha-demo", "A2A", "v1", `{"name":"alpha"}`)))
	require.NoError(t, agents.Upsert(ctx, "a2a-server/agent-beta",
		makeAgent("agent-beta-demo", "A2A", "v1", `{"name":"beta"}`)))

	t.Run("агенты в кеше, правил нет → list пуст", func(t *testing.T) {
		uris := listURIs(t, baseURL, session, clientDN)
		require.Empty(t, uris)
	})

	t.Run("нет правил → read denied для обоих агентов", func(t *testing.T) {
		_, rpcErr := readAgentCard(t, baseURL, session, alphaURI, clientDN)
		require.NotNil(t, rpcErr)

		_, rpcErr = readAgentCard(t, baseURL, session, betaURI, clientDN)
		require.NotNil(t, rpcErr)
	})

	t.Run("добавляем правило только для alpha → list показывает только alpha", func(t *testing.T) {
		require.NoError(t, rules.Upsert(ctx, "a2a-server/alpha-beta-rules",
			makeRuleSlice(ruleEntry{"agent-alpha-demo", []string{"CI11111111"}})))

		uris := listURIs(t, baseURL, session, clientDN)
		require.ElementsMatch(t, []string{alphaURI}, uris)

		_, rpcErr := readAgentCard(t, baseURL, session, betaURI, clientDN)
		require.NotNil(t, rpcErr, "beta должен быть недоступен")
	})

	t.Run("обновляем правило — добавляем beta → list показывает оба", func(t *testing.T) {
		require.NoError(t, rules.Upsert(ctx, "a2a-server/alpha-beta-rules",
			makeRuleSlice(
				ruleEntry{"agent-alpha-demo", []string{"CI11111111"}},
				ruleEntry{"agent-beta-demo", []string{"CI11111111"}},
			)))

		uris := listURIs(t, baseURL, session, clientDN)
		require.ElementsMatch(t, []string{alphaURI, betaURI}, uris)
	})

	t.Run("разные клиенты в одном namespace видят только своих агентов", func(t *testing.T) {
		// CI22222222 получает доступ только к beta через отдельный rule slice.
		require.NoError(t, rules.Upsert(ctx, "a2a-server/ci2-rules",
			makeRuleSlice(ruleEntry{"agent-beta-demo", []string{"CI22222222"}})))
		defer rules.Delete(ctx, "a2a-server/ci2-rules") //nolint:errcheck

		// CI11111111 видит оба агента (из alpha-beta-rules).
		uris := listURIs(t, baseURL, session, clientDN)
		require.ElementsMatch(t, []string{alphaURI, betaURI}, uris)

		// CI22222222 видит только beta (из ci2-rules), alpha — нет.
		uris = listURIs(t, baseURL, session, "CN=CI22222222,O=TestOrg")
		require.ElementsMatch(t, []string{betaURI}, uris)
	})

	t.Run("удаляем правило → list снова пуст", func(t *testing.T) {
		require.NoError(t, rules.Delete(ctx, "a2a-server/alpha-beta-rules"))

		uris := listURIs(t, baseURL, session, clientDN)
		require.Empty(t, uris)
	})
}

// ──────────────────────────────────────────────
// Тест 3: изоляция по namespace
// ──────────────────────────────────────────────

// TestMCPIntegration_MultiNamespace проверяет, что каждый клиент видит
// только агентов, к которым у него есть права, независимо от namespace ключа.
func TestMCPIntegration_MultiNamespace(t *testing.T) {
	ctx := t.Context()

	agents := agententry.NewMemoryCache()
	rules := accessrule.NewMemoryCache()

	baseURL := startTestServer(t, agents, rules)
	session := initSession(t, baseURL)

	// agent-alpha из namespace a2a-server → доступен CI11111111
	require.NoError(t, agents.Upsert(ctx, "a2a-server/agent-alpha",
		makeAgent("agent-alpha-demo", "A2A", "v1", `{"name":"alpha"}`)))
	require.NoError(t, rules.Upsert(ctx, "a2a-server/alpha-rules",
		makeRuleSlice(ruleEntry{"agent-alpha-demo", []string{"CI11111111"}})))

	// translator из namespace a2a-crd → доступен CI22222222 и CI11111111
	require.NoError(t, agents.Upsert(ctx, "a2a-crd/translator",
		makeAgent("translator", "ACP", "v1", `{"name":"translator"}`)))
	require.NoError(t, rules.Upsert(ctx, "a2a-crd/crd-rules",
		makeRuleSlice(ruleEntry{"translator", []string{"CI22222222", "CI11111111"}})))

	t.Run("CI11111111 видит агентов из обоих namespace сразу", func(t *testing.T) {
		uris := listURIs(t, baseURL, session, "CN=CI11111111,O=TestOrg")
		require.ElementsMatch(t, []string{
			"agent://agent-alpha-demo/A2A/v1",
			"agent://translator/ACP/v1",
		}, uris)
	})

	t.Run("CI22222222 видит только translator из a2a-crd, agent-alpha недоступен", func(t *testing.T) {
		uris := listURIs(t, baseURL, session, "CN=CI22222222,O=TestOrg")
		require.ElementsMatch(t, []string{"agent://translator/ACP/v1"}, uris)

		_, rpcErr := readAgentCard(t, baseURL, session, "agent://agent-alpha-demo/A2A/v1", "CN=CI22222222,O=TestOrg")
		require.NotNil(t, rpcErr, "CI22222222 не должен видеть agent-alpha")
	})

	t.Run("CI33333333 (без правил) не видит ничего", func(t *testing.T) {
		uris := listURIs(t, baseURL, session, "CN=CI33333333,O=TestOrg")
		require.Empty(t, uris)
	})
}

// ──────────────────────────────────────────────
// Тест 4: составной CN
// ──────────────────────────────────────────────

// TestMCPIntegration_CompositeCN проверяет логику составного CN:
// запись "CI33333333,CI00000110" в accessList требует наличия
// обоих идентификаторов в заголовке x-agent-CN клиента.
func TestMCPIntegration_CompositeCN(t *testing.T) {
	ctx := t.Context()

	agents := agententry.NewMemoryCache()
	rules := accessrule.NewMemoryCache()

	baseURL := startTestServer(t, agents, rules)
	session := initSession(t, baseURL)

	const agentURI = "agent://calc-agent/A2A/v2"

	require.NoError(t, agents.Upsert(ctx, "a2a-server/calc-agent",
		makeAgent("calc-agent", "A2A", "v2", `{"name":"calc-agent","version":"v2"}`)))

	require.NoError(t, rules.Upsert(ctx, "a2a-server/calc-rules",
		makeRuleSlice(ruleEntry{"calc-agent", []string{"CI33333333,CI00000110"}})))

	t.Run("оба CI присутствуют → read доступен", func(t *testing.T) {
		card, rpcErr := readAgentCard(t, baseURL, session, agentURI, "CN=CI33333333,CI00000110,O=TestOrg")
		require.Nil(t, rpcErr)
		require.JSONEq(t, `{"name":"calc-agent","version":"v2"}`, card)
	})

	t.Run("только первый CI → denied", func(t *testing.T) {
		_, rpcErr := readAgentCard(t, baseURL, session, agentURI, "CN=CI33333333,O=TestOrg")
		require.NotNil(t, rpcErr, "CI00000110 отсутствует — доступ должен быть закрыт")
	})

	t.Run("только второй CI → denied", func(t *testing.T) {
		_, rpcErr := readAgentCard(t, baseURL, session, agentURI, "CN=CI00000110,O=TestOrg")
		require.NotNil(t, rpcErr, "CI33333333 отсутствует — доступ должен быть закрыт")
	})

	t.Run("list: полный составной CN видит агента", func(t *testing.T) {
		uris := listURIs(t, baseURL, session, "CN=CI33333333,CI00000110,O=TestOrg")
		require.ElementsMatch(t, []string{agentURI}, uris)
	})

	t.Run("list: неполный CN → список пуст", func(t *testing.T) {
		uris := listURIs(t, baseURL, session, "CN=CI33333333,O=TestOrg")
		require.Empty(t, uris)
	})
}

// ──────────────────────────────────────────────
// Тест 5: handshake подтверждения сессии
// ──────────────────────────────────────────────

// TestMCPIntegration_InitializedHandshake проверяет, что MCP сервер требует
// notifications/initialized после initialize и отклоняет другие запросы без подтверждения.
func TestMCPIntegration_InitializedHandshake(t *testing.T) {
	agents := agententry.NewMemoryCache()
	rules := accessrule.NewMemoryCache()
	baseURL := startTestServer(t, agents, rules)

	t.Run("neg: запрос до initialized → отклонён", func(t *testing.T) {
		body, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "initialize",
			"params": map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{},
				"clientInfo":      map[string]any{"name": "integration-test", "version": "1.0"},
			},
		})
		req, _ := http.NewRequest(http.MethodPost, baseURL, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		sessionID := resp.Header.Get("Mcp-Session-Id")
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		require.NotEmpty(t, sessionID)

		listBody, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      2,
			"method":  "resources/list",
			"params":  map[string]any{},
		})
		req, _ = http.NewRequest(http.MethodPost, baseURL, bytes.NewBuffer(listBody))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Mcp-Session-Id", sessionID)
		resp, err = http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		var rpcResp rpcResponse
		raw, _ := io.ReadAll(resp.Body)
		require.NoError(t, json.Unmarshal(raw, &rpcResp))
		require.NotNil(t, rpcResp.Error, "ожидалась ошибка без initialized")
		require.Equal(t, -32600, rpcResp.Error.Code)
	})

	t.Run("pos: после initialized → запрос OK", func(t *testing.T) {
		ctx := t.Context()
		require.NoError(t, agents.Upsert(ctx, "ns/agent",
			makeAgent("agent1", "A2A", "v1", `{"name":"agent1"}`)))
		require.NoError(t, rules.Upsert(ctx, "ns/rules",
			makeRuleSlice(ruleEntry{"agent1", []string{"CI1"}})))

		body, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "initialize",
			"params": map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{},
				"clientInfo":      map[string]any{"name": "integration-test", "version": "1.0"},
			},
		})
		req, _ := http.NewRequest(http.MethodPost, baseURL, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		sessionID := resp.Header.Get("Mcp-Session-Id")
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		require.NotEmpty(t, sessionID)

		sendInitialized(t, baseURL, sessionID)

		uris := listURIs(t, baseURL, sessionID, "CN=CI1,O=TestOrg")
		require.Contains(t, uris, "agent://agent1/A2A/v1")
	})
}
