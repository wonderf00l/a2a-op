# Helm e2e сценарий: AgentEntry + AccessRuleSlice lifecycle

Сквозной тест через Helm-чарты: контроллер развёрнут в кластере, MCP сервер доступен
через port-forward или Istio ingress. Сценарий проходит полный цикл CRUD для обоих типов
ресурсов и проверяет, что кэш и политики доступа отражают изменения в реальном времени.

---

## Тестовые данные

| Ресурс | name | agentId | URI | CN доступа |
| --- | --- | --- | --- | --- |
| AgentEntry | weather-agent | weather-agent-demo | `agent://weather-agent-demo/A2A/v1` | CI11111111 |
| AgentEntry | agent-alpha | agent-alpha-demo | `agent://agent-alpha-demo/A2A/v1` | CI11111111 |
| AgentEntry | agent-beta | agent-beta-demo | `agent://agent-beta-demo/A2A/v1` | *(добавляется в ч.2)* |
| AgentEntry | translator (a2a-crd) | translator | `agent://translator/ACP/v1` | CI22222222 |

---

## Предусловия

```bash
# Helm-чарты задеплоены (контроллер, ingress, egress, клиент)
kubectl get pods -n a2a-server
kubectl get pods -n a2a-client
```

```bash
# Убедиться что оба namespace присутствуют в watchNamespaces контроллера
kubectl get cm -n a2a-server runtime-agent-registry-config -o yaml
```

Ожидается `watchNamespaces: [a2a-server, a2a-crd]`. Если `a2a-crd` отсутствует — добавить в ConfigMap и перезапустить под контроллера.

```bash
# Создать namespace a2a-crd (если не существует)
kubectl create namespace a2a-crd --dry-run=client -o yaml | kubectl apply -f -
```

---

## Шаг 0. Инициализация MCP сессии

Выполнить один раз. Переменную `SESSION` использовать во всех последующих запросах.

```bash
# Смотреть заголовок Mcp-Session-Id в verbose-выводе (< mcp-session-id: ...)
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"helm-e2e","version":"1.0"}}}'
```

```bash
# Скопировать значение заголовка Mcp-Session-Id из предыдущего ответа
SESSION="<вставить>"
echo "SESSION=$SESSION"
```

Ожидаемое тело ответа:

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

## Часть 1. Жизненный цикл AgentEntry

> **Важно:** чтобы MCP-запросы возвращали результаты, необходимо наличие AccessRuleSlice
> с разрешением для нашего клиента. Поэтому правила создаём **до** AgentEntry —
> так list/read сразу работает после появления агента в кэше.

### 1.1. Создать AccessRuleSlice для weather-agent-demo

```bash
kubectl apply -n a2a-server -f - <<'EOF'
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntryAccessRuleSlice
metadata:
  name: weather-rules
spec:
  rules:
    - agentEntry:
        agentId: weather-agent-demo
      accessList:
        - CI11111111
EOF
```

```bash
kubectl get aears weather-rules -n a2a-server
```

Ожидается: `Phase=Stored`.

---

### 1.2. resources/list — агентов ещё нет

Правила есть, но AgentEntry ещё не создан — список пуст.

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":2,"method":"resources/list","params":{}}'
```

Ожидается: `"resources": []`.

---

### 1.3. Создать AgentEntry weather-agent

```bash
kubectl apply -n a2a-server -f - <<'EOF'
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntry
metadata:
  name: weather-agent
spec:
  name: Weather Agent
  description: Агент для получения данных о погоде
  agentId: weather-agent-demo
  agentVersion: v1
  protocol: A2A
  transport:
    type: REST
    host: weather-agent.a2a-server.svc.cluster.local
    port: 8080
    basePath: /api/v1
  agentCard: '{"skills":["get_weather","get_forecast"],"version":"1.0"}'
EOF
```

```bash
kubectl get ae weather-agent -n a2a-server
```

Ожидается: `Phase=Stored`.

---

### 1.4. resources/list — weather-agent появился в кэше

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":3,"method":"resources/list","params":{}}'
```

Ожидается: 1 запись с URI `agent://weather-agent-demo/A2A/v1`.

---

### 1.5. resources/read — читаем agentCard

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"agent://weather-agent-demo/A2A/v1"}}'
```

Ожидается: `result.contents[0].text` = `{"skills":["get_weather","get_forecast"],"version":"1.0"}`.

---

### 1.6. Обновить AgentEntry — новая версия agentCard

```bash
kubectl apply -n a2a-server -f - <<'EOF'
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntry
metadata:
  name: weather-agent
spec:
  name: Weather Agent
  description: Агент для получения данных о погоде (обновлён)
  agentId: weather-agent-demo
  agentVersion: v1
  protocol: A2A
  transport:
    type: REST
    host: weather-agent.a2a-server.svc.cluster.local
    port: 8080
    basePath: /api/v2
  agentCard: '{"skills":["get_weather","get_forecast","get_alerts"],"version":"1.1"}'
EOF
```

---

### 1.7. resources/read — кэш обновился

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":5,"method":"resources/read","params":{"uri":"agent://weather-agent-demo/A2A/v1"}}'
```

Ожидается: `version` = `"1.1"`, добавлен навык `"get_alerts"`.

---

### 1.8. Удалить AgentEntry weather-agent

```bash
kubectl delete ae weather-agent -n a2a-server
```

---

### 1.9. resources/list — агент исчез из кэша

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":6,"method":"resources/list","params":{}}'
```

Ожидается: `"resources": []` — удаление AgentEntry немедленно отражается в кэше.
Правила (weather-rules) по-прежнему существуют, но агент удалён.

---

## Часть 2. Жизненный цикл AccessRuleSlice

### 2.1. Создать два AgentEntry: agent-alpha и agent-beta

```bash
kubectl apply -n a2a-server -f - <<'EOF'
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntry
metadata:
  name: agent-alpha
spec:
  name: Alpha Agent
  description: Первый тестовый агент
  agentId: agent-alpha-demo
  agentVersion: v1
  protocol: A2A
  transport:
    type: REST
    host: agent-alpha.a2a-server.svc.cluster.local
    port: 8081
  agentCard: '{"name":"alpha","role":"primary"}'
---
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntry
metadata:
  name: agent-beta
spec:
  name: Beta Agent
  description: Второй тестовый агент
  agentId: agent-beta-demo
  agentVersion: v1
  protocol: A2A
  transport:
    type: REST
    host: agent-beta.a2a-server.svc.cluster.local
    port: 8082
  agentCard: '{"name":"beta","role":"secondary"}'
EOF
```

```bash
kubectl get ae -n a2a-server
```

Ожидается: agent-alpha и agent-beta с `Phase=Stored`.

---

### 2.2. resources/list — оба агента недоступны (нет правил)

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":7,"method":"resources/list","params":{}}'
```

Ожидается: `"resources": []` — агенты в кэше есть, но доступа к ним нет.

---

### 2.3. resources/read agent-beta — запрещён

Факт существования агента не раскрывается.

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":8,"method":"resources/read","params":{"uri":"agent://agent-beta-demo/A2A/v1"}}'
```

Ожидается: `error.message` содержит "denied".

---

### 2.4. Создать AccessRuleSlice — только agent-alpha

```bash
kubectl apply -n a2a-server -f - <<'EOF'
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntryAccessRuleSlice
metadata:
  name: alpha-beta-rules
spec:
  rules:
    - agentEntry:
        agentId: agent-alpha-demo
      accessList:
        - CI11111111
EOF
```

---

### 2.5. resources/list — видим только agent-alpha

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":9,"method":"resources/list","params":{}}'
```

Ожидается: 1 запись — `agent://agent-alpha-demo/A2A/v1`. agent-beta не виден.

---

### 2.6. Обновить AccessRuleSlice — добавить agent-beta

```bash
kubectl apply -n a2a-server -f - <<'EOF'
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntryAccessRuleSlice
metadata:
  name: alpha-beta-rules
spec:
  rules:
    - agentEntry:
        agentId: agent-alpha-demo
      accessList:
        - CI11111111
    - agentEntry:
        agentId: agent-beta-demo
      accessList:
        - CI11111111
EOF
```

---

### 2.7. resources/list — видим оба агента

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":10,"method":"resources/list","params":{}}'
```

Ожидается: 2 записи — `agent-alpha-demo` и `agent-beta-demo`.

---

### 2.8. Удалить AccessRuleSlice

```bash
kubectl delete aears alpha-beta-rules -n a2a-server
```

---

### 2.9. resources/list — оба агента недоступны (права отозваны)

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":11,"method":"resources/list","params":{}}'
```

Ожидается: `"resources": []` — удаление правил немедленно блокирует доступ.

---

## Часть 3. Несколько namespace: контроллер обрабатывает CR из a2a-crd

Демонстрация того, что контроллер корректно reconcile-ит ресурсы из всех namespace,
перечисленных в `watchNamespaces`, и MCP выдаёт их единым списком.

### 3.1. Создать AgentEntry и AccessRuleSlice в namespace a2a-crd

```bash
kubectl apply -n a2a-crd -f - <<'EOF'
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntry
metadata:
  name: translator
spec:
  name: Translator Agent
  description: Агент перевода текста
  agentId: translator
  agentVersion: v1
  protocol: ACP
  transport:
    type: JSONRPC
    host: translator.a2a-crd.svc.cluster.local
    port: 9090
    basePath: /rpc
  agentCard: '{"name":"translator","version":"v1","capabilities":["translate","detect-language"]}'
EOF
```

```bash
kubectl apply -n a2a-crd -f - <<'EOF'
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntryAccessRuleSlice
metadata:
  name: crd-rules
spec:
  rules:
    - agentEntry:
        agentId: translator
      accessList:
        - CI22222222
EOF
```

```bash
kubectl get ae,aears -n a2a-crd
```

Ожидается: `translator` (AgentEntry) и `crd-rules` (AccessRuleSlice) с `Phase=Stored`.

---

### 3.2. CI22222222 видит translator из a2a-crd

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI22222222,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":12,"method":"resources/list","params":{}}'
```

Ожидается: 1 запись с URI `agent://translator/ACP/v1`.

---

### 3.3. CI11111111 не видит translator (нет правил для него в a2a-crd)

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":13,"method":"resources/list","params":{}}'
```

Ожидается: `"resources": []` — у CI11111111 нет правил в `a2a-crd`.

---

### 3.4. Оба агента одновременно: agent-alpha (a2a-server) + translator (a2a-crd)

Восстановить правило для CI11111111 в `a2a-server` и показать, что каждый клиент видит своё.

```bash
kubectl apply -n a2a-server -f - <<'EOF'
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntryAccessRuleSlice
metadata:
  name: alpha-beta-rules
spec:
  rules:
    - agentEntry:
        agentId: agent-alpha-demo
      accessList:
        - CI11111111
EOF
```

```bash
# CI11111111 видит только agent-alpha из a2a-server
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":14,"method":"resources/list","params":{}}'
```

```bash
# CI22222222 видит только translator из a2a-crd
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI22222222,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":15,"method":"resources/list","params":{}}'
```

Ожидается: каждый клиент видит только своих агентов — namespace изоляция через AccessRuleSlice работает корректно.

---

## Часть 4. Составной CN в accessList

Демонстрация правила, где одна запись в `accessList` содержит несколько CI через запятую.
Доступ получает только клиент, чей `x-agent-CN` содержит **все** перечисленные идентификаторы.

### 4.1. Создать AgentEntry calc-agent

```bash
kubectl apply -n a2a-server -f - <<'EOF'
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntry
metadata:
  name: calc-agent
spec:
  name: Calc Agent
  description: Агент калькулятора
  agentId: calc-agent
  agentVersion: v2
  protocol: A2A
  transport:
    type: REST
    host: calc-agent.a2a-server.svc.cluster.local
    port: 8080
  agentCard: '{"name":"calc-agent","version":"v2","capabilities":["add","subtract","multiply","divide"]}'
EOF
```

```bash
kubectl get ae calc-agent -n a2a-server
```

Ожидается: `Phase=Stored`.

---

### 4.2. Создать AccessRuleSlice с составным CN

Одна запись `"CI33333333,CI00000110"` — требует одновременного наличия обоих CI в заголовке клиента.

```bash
kubectl apply -n a2a-server -f - <<'EOF'
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntryAccessRuleSlice
metadata:
  name: calc-rules
spec:
  rules:
    - agentEntry:
        agentId: calc-agent
      accessList:
        - "CI33333333,CI00000110"
EOF
```

```bash
kubectl get aears calc-rules -n a2a-server
```

Ожидается: `Phase=Stored`.

---

### 4.3. resources/read — доступ РАЗРЕШЁН (оба CI присутствуют)

`CN=CI33333333,CI00000110,O=TestOrg` содержит и `CI33333333`, и `CI00000110`.

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI33333333,CI00000110,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":16,"method":"resources/read","params":{"uri":"agent://calc-agent/A2A/v2"}}'
```

Ожидается: `result.contents[0].text` — JSON карточки агента.

---

### 4.4. resources/read — доступ ЗАПРЕЩЁН (только первый CI)

`CN=CI33333333,O=TestOrg` — `CI00000110` отсутствует.

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI33333333,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":17,"method":"resources/read","params":{"uri":"agent://calc-agent/A2A/v2"}}'
```

Ожидается: `error.message` содержит "denied".

---

### 4.5. resources/read — доступ ЗАПРЕЩЁН (только второй CI)

`CN=CI00000110,O=TestOrg` — `CI33333333` отсутствует.

```bash
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI00000110,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":18,"method":"resources/read","params":{"uri":"agent://calc-agent/A2A/v2"}}'
```

Ожидается: `error.message` содержит "denied".

---

### 4.6. resources/list — только полный составной CN видит агента

```bash
# Должен видеть calc-agent
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI33333333,CI00000110,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":19,"method":"resources/list","params":{}}'
```

```bash
# Не должен видеть calc-agent
curl -v -X POST http://mcp.demo.local:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI33333333,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":20,"method":"resources/list","params":{}}'
```

Ожидается: первый запрос возвращает `[calc-agent]`, второй — `[]`.

---

## Уборка

```bash
kubectl delete ae weather-agent agent-alpha agent-beta calc-agent -n a2a-server --ignore-not-found
kubectl delete aears weather-rules alpha-beta-rules calc-rules -n a2a-server --ignore-not-found
kubectl delete ae translator -n a2a-crd --ignore-not-found
kubectl delete aears crd-rules -n a2a-crd --ignore-not-found
```

---

## Сводная таблица ожиданий

| Шаг | Операция | CN | Ожидание |
| --- | --- | --- | --- |
| 1.2 | list | CI11111111 | `[]` — правила есть, агента нет |
| 1.4 | list | CI11111111 | `[weather-agent-demo]` — появился после создания AgentEntry |
| 1.5 | read weather-agent-demo | CI11111111 | agentCard v1.0 |
| 1.7 | read weather-agent-demo | CI11111111 | agentCard v1.1 (обновлён) |
| 1.9 | list | CI11111111 | `[]` — исчез после delete AgentEntry |
| 2.2 | list | CI11111111 | `[]` — агенты есть, правил нет |
| 2.3 | read agent-beta-demo | CI11111111 | denied |
| 2.5 | list | CI11111111 | `[agent-alpha-demo]` — только alpha |
| 2.7 | list | CI11111111 | `[agent-alpha-demo, agent-beta-demo]` — оба после update rules |
| 2.9 | list | CI11111111 | `[]` — после delete rules |
| 3.2 | list | CI22222222 | `[translator]` — агент из a2a-crd |
| 3.3 | list | CI11111111 | `[]` — нет правил в a2a-crd |
| 3.4 | list | CI11111111 | `[agent-alpha-demo]` — только a2a-server |
| 3.4 | list | CI22222222 | `[translator]` — только a2a-crd |
| 4.3 | read calc-agent | CI33333333,CI00000110 | agentCard — оба CI присутствуют |
| 4.4 | read calc-agent | CI33333333 | denied — CI00000110 отсутствует |
| 4.5 | read calc-agent | CI00000110 | denied — CI33333333 отсутствует |
| 4.6a | list | CI33333333,CI00000110 | `[calc-agent]` |
| 4.6b | list | CI33333333 | `[]` — неполный составной CN |
