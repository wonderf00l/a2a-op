# E2E: составной CN в accessList

Проверяет, что правило вида `"CI33333333,CI00000110"` разрешает доступ
только клиенту, чей CN содержит **оба** идентификатора.

---

## Тестовые данные

| Ресурс | namespace | Назначение |
|---|---|---|
| AgentEntry `compound-agent` | `test` | Целевой агент |
| AgentEntryAccessRuleSlice `compound-rules` | `test` | Правило с составным CN |

Правило доступа:

```yaml
accessList:
  - "CI33333333,CI00000110"   # требует оба CI в строке CN клиента
```

---

## Предусловия

```bash
# CRDs установлены
kubectl apply -f config/crd/bases/

# Контроллер запущен (VS Code → Run & Debug → Run controller или make run)
# Ожидать в логах: "MCP-сервер готов addr=:8090"
```

---

## Шаг 1. Создать CRs

```bash
kubectl apply -f config/samples/e2e-compound-cn/
```

Или по отдельности:

```bash
kubectl apply -f config/samples/e2e-compound-cn/agent.yaml
kubectl apply -f config/samples/e2e-compound-cn/rules.yaml
```

Проверить что контроллер обработал:

```bash
kubectl get agententry compound-agent -n test
# Phase должна быть Stored

kubectl get agententryaccessruleslice compound-rules -n test
# Phase должна быть Stored
```

---

## Шаг 2. Инициализация сессии

```bash
SESSION=$(curl -si -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{
    "jsonrpc": "2.0",
    "id": 1,
    "method": "initialize",
    "params": {
      "protocolVersion": "2024-11-05",
      "capabilities": {},
      "clientInfo": {"name": "e2e-compound-cn", "version": "1.0"}
    }
  }' | grep -i mcp-session-id | awk '{print $2}' | tr -d '\r')

echo "SESSION=$SESSION"
```

---

## Шаг 3. Доступ РАЗРЕШЁН — CN содержит оба CI

`CN=CI33333333-CI00000110` содержит и `CI33333333`, и `CI00000110`.

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" u\
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI33333333-CI00000110,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"agent://compound-agent/A2A/v1"}}' \
  | python3 -m json.tool --no-ensure-ascii
```

**Ожидается:** `result.contents[0].text` — JSON карточки агента.

---

## Шаг 4. Доступ ЗАПРЕЩЁН — CN содержит только первый CI

`CN=CI33333333` — содержит только `CI33333333`, `CI00000110` отсутствует.

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI33333333,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"agent://compound-agent/A2A/v1"}}' \
  | python3 -m json.tool --no-ensure-ascii
```

**Ожидается:** `error` — доступ запрещён.

---

## Шаг 5. Доступ ЗАПРЕЩЁН — CN содержит только второй CI

`CN=CI00000110` — содержит только `CI00000110`, `CI33333333` отсутствует.

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI00000110,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"agent://compound-agent/A2A/v1"}}' \
  | python3 -m json.tool --no-ensure-ascii
```

**Ожидается:** `error` — доступ запрещён.

---

## Шаг 6. resources/list — только правильный CN видит агента

```bash
# Должен видеть compound-agent
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI33333333-CI00000110,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":5,"method":"resources/list","params":{}}' \
  | python3 -m json.tool --no-ensure-ascii

# Не должен видеть compound-agent
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI33333333,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":6,"method":"resources/list","params":{}}' \
  | python3 -m json.tool --no-ensure-ascii
```

---

## Шаг 7. Очистка

```bash
kubectl delete -f config/samples/e2e-compound-cn/
```

---

## Сводка ожидаемых результатов

| Шаг | x-agent-CN | Операция | Ожидание |
|---|---|---|---|
| 3 | `CN=CI33333333-CI00000110,...` | read | agentCard JSON |
| 4 | `CN=CI33333333,...` | read | ошибка: запрещён |
| 5 | `CN=CI00000110,...` | read | ошибка: запрещён |
| 6a | `CN=CI33333333-CI00000110,...` | list | compound-agent виден |
| 6b | `CN=CI33333333,...` | list | compound-agent не виден |
