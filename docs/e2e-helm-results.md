# E2E результаты: Helm-деплой в кластер

**Дата:** 2026-04-09  
**Деплой:** Helm-релиз `runtime-agent-registry`, namespace `default`  
**Pod:** `runtime-agent-registry-69c4795b5-dwkzz` (image: `my-manager`)  
**Service:** `runtime-agent-registry-mcp-service` (ClusterIP, порт 8090)  
**Доступ:** `kubectl port-forward svc/runtime-agent-registry-mcp-service 8090:8090`

---

## Конфигурация контроллера (ConfigMap)

```yaml
watchNamespaces:
  - "default"
  - "test"
mcpAddr: ":8090"
logLevel: "info"
```

---

## Состояние CRs на момент тестирования

### AgentEntry

| namespace | name           | agentId       | version | protocol | phase  |
|-----------|----------------|---------------|---------|----------|--------|
| default   | agententry-sample | agent-001  | 1.0.0   | A2A      | Stored |
| default   | calc-agent     | calc-agent    | v2      | A2A      | Stored |
| default   | weather-agent  | weather-agent | v1      | A2A      | Stored |
| test      | compound-agent | compound-agent| v1      | A2A      | Stored |
| test      | data-agent     | data-agent    | v1      | A2A      | Stored |
| test      | nlp-agent      | nlp-agent     | v3      | LAP      | Stored |
| test      | translator     | translator    | v1      | ACP      | Stored |

### AgentEntryAccessRuleSlice

| namespace | name                              | phase  |
|-----------|-----------------------------------|--------|
| default   | default-rules                     | Stored |
| test      | agententryaccessruleslice-sample  | Stored |
| test      | agententryaccessruleslice-sample-1| Stored |
| test      | compound-rules                    | Stored |
| test      | test-rules                        | Stored |

---

## Результаты тестирования

**Session-Id:** `mcp-session-5e7f9f48-53c2-4397-8566-cb5cd1c57af0`

---

### STEP 1: initialize

```json
{
    "jsonrpc": "2.0",
    "id": 1,
    "result": {
        "protocolVersion": "2024-11-05",
        "capabilities": {
            "resources": {}
        },
        "serverInfo": {
            "name": "a2a-agent-registry",
            "version": "v1alpha2"
        }
    }
}
```

**Результат:** PASS

---

### STEP 2: resources/list — CI11111111

Ожидается: weather-agent, translator.

```json
{
    "jsonrpc": "2.0",
    "id": 2,
    "result": {
        "resources": [
            {
                "uri": "agent://weather-agent/A2A/v1",
                "name": "Weather Agent",
                "mimeType": "application/json"
            },
            {
                "uri": "agent://translator/ACP/v1",
                "name": "Translator Agent",
                "mimeType": "application/json"
            }
        ]
    }
}
```

**Результат:** PASS

---

### STEP 3: resources/list — CI22222222

Ожидается: calc-agent.

```json
{
    "jsonrpc": "2.0",
    "id": 3,
    "result": {
        "resources": [
            {
                "uri": "agent://calc-agent/A2A/v2",
                "name": "Calc Agent",
                "mimeType": "application/json"
            }
        ]
    }
}
```

**Результат:** PASS

---

### STEP 4: resources/list — CI33333333-CI00000110 (составной CN)

Ожидается: nlp-agent, translator, compound-agent (новый агент с правилом для составного CN).

```json
{
    "jsonrpc": "2.0",
    "id": 4,
    "result": {
        "resources": [
            {
                "uri": "agent://nlp-agent/LAP/v3",
                "name": "NLP Agent",
                "mimeType": "application/json"
            },
            {
                "uri": "agent://translator/ACP/v1",
                "name": "Translator Agent",
                "mimeType": "application/json"
            },
            {
                "uri": "agent://compound-agent/A2A/v1",
                "name": "Compound CN Test Agent",
                "mimeType": "application/json"
            }
        ]
    }
}
```

**Результат:** PASS

---

### STEP 5: resources/list — CI33333333 (без составного CI)

Ожидается: только nlp-agent (translator и compound-agent недоступны без CI00000110 в CN).

```json
{
    "jsonrpc": "2.0",
    "id": 5,
    "result": {
        "resources": [
            {
                "uri": "agent://nlp-agent/LAP/v3",
                "name": "NLP Agent",
                "mimeType": "application/json"
            }
        ]
    }
}
```

**Результат:** PASS

---

### STEP 6: resources/list — без заголовка x-agent-CN

Ожидается: пустой список.

```json
{
    "jsonrpc": "2.0",
    "id": 6,
    "result": {
        "resources": []
    }
}
```

**Результат:** PASS

---

### STEP 7: resources/read weather-agent — CI11111111 (успех)

```json
{
    "jsonrpc": "2.0",
    "id": 7,
    "result": {
        "contents": [
            {
                "uri": "agent://weather-agent/A2A/v1",
                "mimeType": "application/json",
                "text": "{\"name\":\"weather-agent\",\"version\":\"v1\",\"description\":\"Агент прогноза погоды\",\"capabilities\":[\"forecast\",\"current\"]}"
            }
        ]
    }
}
```

**Результат:** PASS

---

### STEP 8: resources/read translator — CI33333333-CI00000110 (успех)

```json
{
    "jsonrpc": "2.0",
    "id": 8,
    "result": {
        "contents": [
            {
                "uri": "agent://translator/ACP/v1",
                "mimeType": "application/json",
                "text": "{\"name\":\"translator\",\"version\":\"v1\",\"description\":\"Агент перевода текста\",\"capabilities\":[\"translate\",\"detect-language\"]}"
            }
        ]
    }
}
```

**Результат:** PASS

---

### STEP 9: resources/read calc-agent — CI11111111 (запрещён)

```json
{
    "jsonrpc": "2.0",
    "id": 9,
    "error": {
        "code": -32603,
        "message": "access to agent card calc-agent/A2A/v2 denied"
    }
}
```

**Результат:** PASS  
**Замечание:** сообщение об ошибке на английском — в предыдущем локальном запуске было на русском с указанием CN клиента. Расхождение связано со сборкой образа `my-manager` из другой версии кода.

---

### STEP 10: resources/read data-agent — CI11111111 (нет правил → запрещён)

```json
{
    "jsonrpc": "2.0",
    "id": 10,
    "error": {
        "code": -32603,
        "message": "access to agent card data-agent/A2A/v1 denied"
    }
}
```

**Результат:** PASS — факт существования агента не раскрывается.

---

### STEP 11: resources/read ghost-agent — CI11111111 (агент не существует)

```json
{
    "jsonrpc": "2.0",
    "id": 11,
    "error": {
        "code": -32603,
        "message": "access to agent card ghost-agent/A2A/v1 denied"
    }
}
```

**Результат:** PASS — ответ идентичен "запрещён", существование агента не раскрывается.

---

### STEP 12: resources/read — невалидный URI (схема не agent://)

```json
{
    "jsonrpc": "2.0",
    "id": 12,
    "error": {
        "code": -32002,
        "message": "handler not found for resource URI 'http://wrong-scheme/agent': resource not found"
    }
}
```

**Результат:** PASS

---

## Итоговая таблица

| Шаг | Операция          | Клиент (x-agent-CN)     | Ожидание                              | Результат |
|-----|-------------------|-------------------------|---------------------------------------|-----------|
| 1   | initialize        | —                       | serverInfo a2a-agent-registry v1alpha2| PASS      |
| 2   | list              | CI11111111              | weather-agent, translator             | PASS      |
| 3   | list              | CI22222222              | calc-agent                            | PASS      |
| 4   | list              | CI33333333-CI00000110   | nlp-agent, translator, compound-agent | PASS      |
| 5   | list              | CI33333333              | только nlp-agent                      | PASS      |
| 6   | list              | —                       | []                                    | PASS      |
| 7   | read weather-agent| CI11111111              | agentCard JSON                        | PASS      |
| 8   | read translator   | CI33333333-CI00000110   | agentCard JSON                        | PASS      |
| 9   | read calc-agent   | CI11111111              | запрещён (чужой агент)                | PASS      |
| 10  | read data-agent   | CI11111111              | запрещён (нет правил)                 | PASS      |
| 11  | read ghost-agent  | CI11111111              | запрещён (агент не существует)        | PASS      |
| 12  | read http://...   | CI11111111              | ошибка парсинга URI (-32002)          | PASS      |

**Все проверки: PASS**

---

## Наблюдения

1. **Сообщения об ошибках на английском** — в текущей сборке (`my-manager`) сообщения вида `"access to agent card ... denied"`, тогда как в локальном запуске (`docs/mcp-smoke-results.txt`) они были на русском с указанием CN клиента. Образ собран из версии до локализации сообщений.

2. **compound-agent** — новый агент в namespace `test` с правилом для составного CN `CI33333333-CI00000110`, корректно виден при запросе с полным составным CN и не виден при CI33333333 отдельно.

3. **Логи пода** — все запросы логируются на уровне `debug` с полями `cn` и `uri`, reconciler корректно записал все 7 AgentEntry и все 5 AccessRuleSlice при старте.
