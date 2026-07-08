# MCP Smoke: сценарий ручной проверки

## Тестовые данные

| Агент | URI | Протокол | Транспорт | Доступ |
|---|---|---|---|---|
| Weather Agent | `agent://weather-agent/A2A/v1` | A2A | REST :8080 | CI11111111 |
| Calc Agent | `agent://calc-agent/A2A/v2` | A2A | REST :8080 | CI22222222 |
| Translator Agent | `agent://translator/ACP/v1` | ACP | JSONRPC :9090 | CI11111111, CI33333333 |
| NLP Agent | `agent://nlp-agent/LAP/v3` | LAP | gRPC :50051 | CI33333333 |
| Data Agent | `agent://data-agent/A2A/v1` | A2A | REST :8080 | *(нет правил)* |

## Запуск сервера

```bash
go run ./cmd/mcp-smoke
# Сервер готов: MCP-сервер готов addr=:8090
```

Или через VS Code: Run & Debug → **MCP Smoke Server** → F5.

## Подготовка: инициализация сессии

Каждая сессия начинается с `initialize`. Запускать один раз, SESSION использовать во всех последующих запросах.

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
      "clientInfo": {"name": "smoke-test", "version": "1.0"}
    }
  }' | grep -i mcp-session-id | awk '{print $2}' | tr -d '\r')

echo "SESSION=$SESSION"
```

Ожидаемый ответ:
```json
{
  "result": {
    "protocolVersion": "2024-11-05",
    "capabilities": {"resources": {}},
    "serverInfo": {"name": "a2a-agent-registry", "version": "v1alpha2"}
  }
}
```

---

## Сценарии

### 1. resources/list — фильтрация по клиенту

**CI11111111 → должен видеть: weather-agent, translator**

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":2,"method":"resources/list","params":{}}' \
  | python3 -m json.tool --no-ensure-ascii
```

**CI22222222 → должен видеть: calc-agent**

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI22222222,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":3,"method":"resources/list","params":{}}' \
  | python3 -m json.tool --no-ensure-ascii
```

**CI33333333 → должен видеть: translator, nlp-agent**

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI33333333,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":4,"method":"resources/list","params":{}}' \
  | python3 -m json.tool --no-ensure-ascii
```

**Без x-agent-CN → пустой список**

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -d '{"jsonrpc":"2.0","id":5,"method":"resources/list","params":{}}' \
  | python3 -m json.tool --no-ensure-ascii
```

---

### 2. resources/read — успешное чтение

**CI11111111 читает weather-agent**

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":6,"method":"resources/read","params":{"uri":"agent://weather-agent/A2A/v1"}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: `result.contents[0].text` — JSON карточки агента.

**CI33333333 читает translator (ACP/JSONRPC)**

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI33333333,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":7,"method":"resources/read","params":{"uri":"agent://translator/ACP/v1"}}' \
  | python3 -m json.tool --no-ensure-ascii
```

---

### 3. resources/read — доступ запрещён

**CI11111111 пытается читать calc-agent (чужой агент)**

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":8,"method":"resources/read","params":{"uri":"agent://calc-agent/A2A/v2"}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: `error.message` содержит "запрещён".

**CI11111111 пытается читать data-agent (нет правил)**

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":9,"method":"resources/read","params":{"uri":"agent://data-agent/A2A/v1"}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: тот же "запрещён" — факт существования агента не раскрывается.

---

### 4. resources/read — ошибки запроса

**Несуществующий агент (при наличии доступа он был бы "не найден")**

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":10,"method":"resources/read","params":{"uri":"agent://ghost-agent/A2A/v1"}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: "запрещён" (правила не найдены → доступ отклонён до проверки наличия).

**Невалидный URI (неверная схема)**

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":11,"method":"resources/read","params":{"uri":"http://wrong-scheme/agent"}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: `error` от mcp-go ("handler not found" — URI не совпал с шаблоном `agent://`).
