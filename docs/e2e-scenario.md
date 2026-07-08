# E2E сценарий: Controller → Cache → MCP Server

Полный сквозной тест: контроллер запущен в debug-режиме (VS Code), CRs создаются
через kubectl в namespace `default` и `test`, MCP-сервер слушает на `:8090`.

---

## Тестовые данные

| namespace | Агент | URI | Протокол/Транспорт | Клиент(ы) |
|---|---|---|---|---|
| default | weather-agent | `agent://weather-agent/A2A/v1` | A2A / REST | CI11111111 |
| default | calc-agent | `agent://calc-agent/A2A/v2` | A2A / REST | CI22222222 |
| test | translator | `agent://translator/ACP/v1` | ACP / JSONRPC | CI11111111, CI33333333-CI00000110 (составной) |
| test | nlp-agent | `agent://nlp-agent/LAP/v3` | LAP / gRPC | CI33333333 |
| test | data-agent | `agent://data-agent/A2A/v1` | A2A / REST | *(нет правил)* |

---

## Шаг 0. Предусловия

```bash
# minikube работает
kubectl get nodes

# CRDs установлены
kubectl apply -f config/crd/bases/

# namespace test существует
kubectl create namespace test --dry-run=client -o yaml | kubectl apply -f -

# Запустить контроллер: VS Code → Run & Debug → "Run controller (minikube)" → F5
# Дождаться в логах: "MCP-сервер готов addr=:8090"
```

---

## Шаг 1. Применить CRs

```bash
kubectl apply -f config/samples/default-agents.yaml
kubectl apply -f config/samples/default-rules.yaml
kubectl apply -f config/samples/test-agents.yaml
kubectl apply -f config/samples/test-rules.yaml
```

---

## Шаг 2. Проверить статус (контроллер обработал)

```bash
kubectl get agententry -n default
# Ожидается: weather-agent и calc-agent с Phase=Stored

kubectl get agententry -n test
# Ожидается: translator, nlp-agent, data-agent с Phase=Stored

kubectl get agententryaccessruleslice -n default
# Ожидается: default-rules с Phase=Stored

kubectl get agententryaccessruleslice -n test
# Ожидается: test-rules с Phase=Stored
```

---

## Шаг 3. Инициализация MCP сессии

Выполнить один раз. Переменную `SESSION` использовать во всех последующих запросах.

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
      "clientInfo": {"name": "e2e-test", "version": "1.0"}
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

## Шаг 4. resources/list — CI11111111

Должен видеть: **weather-agent**, **translator**.

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":2,"method":"resources/list","params":{}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: 2 записи с URI `agent://weather-agent/A2A/v1` и `agent://translator/ACP/v1`.

---

## Шаг 5. resources/list — CI22222222

Должен видеть: **calc-agent**.

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI22222222,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":3,"method":"resources/list","params":{}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: 1 запись с URI `agent://calc-agent/A2A/v2`.

---

## Шаг 6. resources/list — CI33333333-CI00000110

Правило translator содержит составной CN `"CI33333333,CI00000110"` — оба CI должны присутствовать в строке клиента.

Должен видеть: **translator**, **nlp-agent**.

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI33333333-CI00000110,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":4,"method":"resources/list","params":{}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: 2 записи с URI `agent://translator/ACP/v1` и `agent://nlp-agent/LAP/v3`.

Для сравнения — CI33333333 без CI00000110 видит только **nlp-agent**:

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI33333333,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":4,"method":"resources/list","params":{}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: 1 запись — только `agent://nlp-agent/LAP/v3`.

---

## Шаг 7. resources/list — без заголовка

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -d '{"jsonrpc":"2.0","id":5,"method":"resources/list","params":{}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: пустой список `"resources": []`.

---

## Шаг 8. resources/read — успех: CI11111111 читает weather-agent

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":6,"method":"resources/read","params":{"uri":"agent://weather-agent/A2A/v1"}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: `result.contents[0].text` содержит JSON карточки weather-agent.

---

## Шаг 9. resources/read — успех: CI33333333-CI00000110 читает translator

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI33333333-CI00000110,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":7,"method":"resources/read","params":{"uri":"agent://translator/ACP/v1"}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: `result.contents[0].text` содержит JSON карточки translator.

---

## Шаг 10. resources/read — запрещён: CI11111111 → calc-agent (чужой агент)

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

---

## Шаг 11. resources/read — запрещён: CI11111111 → data-agent (нет правил)

Факт существования агента не раскрывается — ответ идентичен "запрещён".

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":9,"method":"resources/read","params":{"uri":"agent://data-agent/A2A/v1"}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: `error.message` содержит "запрещён".

---

## Шаг 12. resources/read — несуществующий агент: ghost-agent

Правила не найдены → доступ отклонён до проверки наличия.

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":10,"method":"resources/read","params":{"uri":"agent://ghost-agent/A2A/v1"}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: `error.message` содержит "запрещён".

---

## Шаг 13. resources/read — невалидный URI

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":11,"method":"resources/read","params":{"uri":"http://wrong-scheme/agent"}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: `error` от mcp-go (URI не совпал с шаблоном `agent://`).

---

## Шаг 14. Удаление CR и проверка инвалидации кеша

```bash
kubectl delete agententry weather-agent -n default
```

Повторный `resources/list` для CI11111111 — weather-agent должен исчезнуть:

```bash
curl -s -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":12,"method":"resources/list","params":{}}' \
  | python3 -m json.tool --no-ensure-ascii
```

Ожидается: 1 запись — только `agent://translator/ACP/v1` (weather-agent удалён из кеша).

---

## Ожидаемые результаты (сводка)

| Шаг | Операция | Клиент | Ожидание |
|---|---|---|---|
| 4 | list | CI11111111 | weather-agent, translator |
| 5 | list | CI22222222 | calc-agent |
| 6 | list | CI33333333-CI00000110 | translator, nlp-agent |
| 6 (доп.) | list | CI33333333 | только nlp-agent |
| 7 | list | — | [] |
| 8 | read weather-agent | CI11111111 | agentCard JSON |
| 9 | read translator | CI33333333-CI00000110 | agentCard JSON |
| 10 | read calc-agent | CI11111111 | запрещён |
| 11 | read data-agent | CI11111111 | запрещён |
| 12 | read ghost-agent | CI11111111 | запрещён |
| 13 | read http://... | CI11111111 | ошибка парсинга URI |
| 14 | list после delete | CI11111111 | только translator |
