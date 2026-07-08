# E2E результаты: составной CN в accessList

Кластер: minikube. Правило: `accessList: ["CI33333333,CI00000110"]` (оба CI обязательны).

---

## Шаг 3 — РАЗРЕШЁН: CN содержит оба CI

`x-agent-CN: CN=CI33333333-CI00000110,O=TestOrg`

```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "result": {
    "contents": [
      {
        "uri": "agent://compound-agent/A2A/v1",
        "mimeType": "application/json",
        "text": "{\"name\":\"compound-agent\",\"version\":\"v1\",\"description\":\"e2e test agent for compound CN\"}"
      }
    ]
  }
}
```

✅ Доступ разрешён — agentCard возвращена.

---

## Шаг 4 — ЗАПРЕЩЁН: CN содержит только первый CI

`x-agent-CN: CN=CI33333333,O=TestOrg`

```json
{
  "jsonrpc": "2.0",
  "id": 3,
  "error": {
    "code": -32603,
    "message": "access to agent card compound-agent/A2A/v1 denied"
  }
}
```

✅ Доступ запрещён — `CI00000110` отсутствует в CN.

---

## Шаг 5 — ЗАПРЕЩЁН: CN содержит только второй CI

`x-agent-CN: CN=CI00000110,O=TestOrg`

```json
{
  "jsonrpc": "2.0",
  "id": 4,
  "error": {
    "code": -32603,
    "message": "access to agent card compound-agent/A2A/v1 denied"
  }
}
```

✅ Доступ запрещён — `CI33333333` отсутствует в CN.

---

## Шаг 6a — resources/list: оба CI → агент виден

`x-agent-CN: CN=CI33333333-CI00000110,O=TestOrg`

```json
{
  "jsonrpc": "2.0",
  "id": 5,
  "result": {
    "resources": [
      {"uri": "agent://compound-agent/A2A/v1", "name": "Compound CN Test Agent", "mimeType": "application/json"},
      {"uri": "agent://nlp-agent/LAP/v3", "name": "NLP Agent", "mimeType": "application/json"}
    ]
  }
}
```

✅ `compound-agent` виден (CI33333333 даёт доступ к nlp-agent через отдельное правило).

---

## Шаг 6b — resources/list: один CI → агент не виден

`x-agent-CN: CN=CI33333333,O=TestOrg`

```json
{
  "jsonrpc": "2.0",
  "id": 6,
  "result": {
    "resources": [
      {"uri": "agent://nlp-agent/LAP/v3", "name": "NLP Agent", "mimeType": "application/json"}
    ]
  }
}
```

✅ `compound-agent` не виден — `CI00000110` отсутствует в CN.

---

## Итог

| Шаг | CN клиента | Ожидание | Результат |
|---|---|---|---|
| 3 | `CI33333333-CI00000110` | разрешён | ✅ agentCard |
| 4 | `CI33333333` | запрещён | ✅ denied |
| 5 | `CI00000110` | запрещён | ✅ denied |
| 6a | `CI33333333-CI00000110` | compound-agent виден | ✅ |
| 6b | `CI33333333` | compound-agent не виден | ✅ |

Логика `matchesClientCN` работает корректно: все части составного правила должны присутствовать в CN клиента.
