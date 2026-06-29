# Runtime Agent Registry

Runtime Agent Registry (RTAR) — Kubernetes-компонент, который сохраняет карточки агентов (`AgentEntry` CRD) и возвращает карточки через MCP API с предварительной проверкой прав доступа на основе `AgentEntryAccessRuleSlice`.

---

## Порядок установки

1. Создать namespace для RTAR и все namespace, из которых компонент должен читать карточки:

```bash
kubectl create namespace a2a-server --dry-run=client -o yaml | kubectl apply -f -
kubectl create namespace a2a-crd --dry-run=client -o yaml | kubectl apply -f -
```

1. Установить или обновить CRD:

```bash
kubectl apply -f config/helm/runtime-agent-registry/crds/
```

CRD размещены в директории `crds/`, поэтому Helm устанавливает их только при первом `install`. Для обновления CRD используйте явный `kubectl apply`.

1. Подготовить values-файл. В `config.watchNamespaces` должны быть перечислены все namespace, где будут создаваться `AgentEntry` и `AgentEntryAccessRuleSlice`.

2. Установить компонент:

```bash
helm upgrade --install runtime-agent-registry \
  config/helm/runtime-agent-registry \
  -n a2a-server \
  -f values-rtar.yaml
```

1. Проверить, что Deployment, Service и ConfigMap созданы:

```bash
kubectl get deploy,svc,cm -n a2a-server
kubectl get ae,aears -A
```

Для локальной проверки MCP можно настроить port-forward:

```bash
kubectl port-forward -n a2a-server svc/runtime-agent-registry-mcp-service 8090:8090
```

---

## Пример values

```yaml
nameOverride: ""
fullnameOverride: ""

registry: registry.example.com
registry_path: /team/runtime-agent-registry
sha256: sha256:0000000000000000000000000000000000000000000000000000000000000000
pullPolicy: IfNotPresent

registry_path_istio: /team/istio/proxyv2
sha256_istio: sha256:1111111111111111111111111111111111111111111111111111111111111111

replicaCount: 1

serviceAccount:
  create: true
  annotations: {}
  name: ""

config:
  watchNamespaces:
    - a2a-server
    - a2a-crd
  logLevel: info

leaderElect: false

healthProbeAddr: ":8081"
metricsAddr: "0"

mcp:
  port: 8090
  addr: ":8090"
  service:
    enabled: true
    type: ClusterIP
    annotations: {}

resources:
  limits:
    cpu: 500m
    memory: 128Mi
  requests:
    cpu: 100m
    memory: 64Mi

securityContext:
  capabilities:
    drop:
      - ALL
  privileged: false
  runAsUser: 13337
  runAsGroup: 13337
  runAsNonRoot: true
  readOnlyRootFilesystem: false
  allowPrivilegeEscalation: false
  seccompProfile:
    type: RuntimeDefault

podSecurityContext:
  runAsNonRoot: true
  seccompProfile:
    type: RuntimeDefault
  fsGroup: 13337

podAnnotations:
  sidecar.istio.io/inject: "true"

podLabels:
  sidecar.istio.io/inject: "true"

istio:
  revision: istio-system
  jwtPolicy: third-party-jwt
  controlPlane: istio-system
  service: istiod-istio-system
  accessPort: 4443

  ingress:
    port: 8080
    selector:
      app: istio-ingressgateway

  egress:
    enabled: true
    resources: {}

  kubeAPI:
    address: 10.96.0.1
    host: kubernetes.default.svc.cluster.local
    port: 443
    resolution: STATIC
    protocol: TLS
```

Значения `registry`, `registry_path`, `sha256`, `registry_path_istio`, `sha256_istio`, `config.watchNamespaces` и параметры `istio.kubeAPI` нужно адаптировать под конкретный кластер и registry. Если Istio egress не используется, задайте `istio.egress.enabled: false`, очистите Istio labels/annotations при необходимости и проверьте требования `values.schema.json`.

---

## Пояснения к values

| Параметр | Назначение |
| --- | --- |
| `nameOverride`, `fullnameOverride` | Переопределение имени Helm-релиза и имён Kubernetes-ресурсов. Если не заданы, используется стандартное имя чарта и release name. |
| `registry`, `registry_path`, `sha256` | Образ контейнера RTAR. Итоговая ссылка формируется как `registry + registry_path @ sha256`. |
| `pullPolicy` | Политика загрузки образа Kubernetes: `IfNotPresent`, `Always` или `Never`. |
| `registry_path_istio`, `sha256_istio` | Образ `istio-proxy` для egress gateway, если в чарте включён Istio egress. |
| `replicaCount` | Количество pod RTAR. Для значения больше `1` включайте `leaderElect: true`. |
| `serviceAccount` | Управляет созданием ServiceAccount и его annotations. Если `create: false`, используется указанный `name` или `default`. |
| `config.watchNamespaces` | Список namespace, где RTAR читает `AgentEntry` и `AgentEntryAccessRuleSlice`. Чарт создаёт `ClusterRole` и `ClusterRoleBinding` для доступа к CRD во всех namespace. |
| `config.logLevel` | Уровень логирования приложения: `trace`, `debug`, `info`, `warn`, `error`. |
| `leaderElect` | Включает leader election controller-runtime. Нужен при нескольких репликах. |
| `healthProbeAddr` | Адрес health/readiness endpoints внутри pod. В Deployment probes используют порт `8081`. |
| `metricsAddr` | Адрес metrics endpoint. Значение `"0"` отключает metrics server. |
| `mcp.port` | Порт контейнера и Kubernetes Service для MCP server. |
| `mcp.addr` | Адрес, который записывается в конфиг RTAR как `mcpAddr`, например `":8090"`. |
| `mcp.service` | Управляет созданием Service для MCP server: `enabled`, `type`, `annotations`. |
| `resources` | CPU и memory requests/limits для основного контейнера RTAR. |
| `securityContext`, `podSecurityContext` | Security context контейнера и pod. По умолчанию компонент запускается non-root. |
| `podAnnotations`, `podLabels` | Дополнительные annotations и labels pod. В примере используются для Istio sidecar injection. |
| `istio.revision` | Если задано, добавляет pod label `istio.io/rev` с указанной ревизией control plane. |
| `istio.ingress` | Параметры ingress gateway, на который устанавливается EnvoyFilter для обработки клиентского сертификата. |
| `istio.egress` | Управляет egress gateway для доступа RTAR к Kubernetes API через Istio. |
| `istio.kubeAPI` | Адрес, host, порт и protocol Kubernetes API для Istio egress-маршрутизации. |

---

## Конфигурация компонента

RTAR загружает конфигурацию из YAML/JSON файла, путь к которому передаётся через флаг `--config`. В Helm-чарте этот файл создаётся ConfigMap `<release-name>-config` и монтируется в pod по пути:

```text
/etc/runtime-agent-registry/config.yaml
```

Deployment запускает manager с аргументом:

```text
--config=/etc/runtime-agent-registry/config.yaml
```

Файл конфигурации содержит параметры приложения:

```yaml
watchNamespaces:
  - a2a-server
  - a2a-crd
mcpAddr: ":8090"
logLevel: "info"
```

| Поле | Описание |
| --- | --- |
| `watchNamespaces` | Namespace, за которыми следит RTAR. Только ресурсы из этих namespace сохраняются в repository и доступны по запросу на MCP server после проверки доступа. |
| `mcpAddr` | TCP-адрес MCP server внутри процесса RTAR. Если порт недоступен, процесс завершится ошибкой при старте. |
| `logLevel` | Уровень логирования RTAR. При пустом или некорректном значении используется `info`. |

Часть параметров Helm не входит в файл конфигурации приложения, а управляет Deployment и Kubernetes-ресурсами:

| Helm value | Как используется |
| --- | --- |
| `healthProbeAddr` | Передаётся в manager как `--health-probe-bind-address`. |
| `metricsAddr` | Передаётся в manager как `--metrics-bind-address`. |
| `leaderElect` | При `true` добавляет флаг `--leader-elect`. |
| `mcp.port` | Используется как `containerPort` и порт Service; должен соответствовать порту из `mcp.addr`. |

---

## Карточки агентов и правила доступа

`AgentEntry` описывает карточку агента. В текущей реализации RTAR сохраняет объект в in-memory cache через repository abstraction. При необходимости может быть реализован другой репозиторий без изменения CRD и MCP API.

Для поиска `AgentEntry` используется бизнес-ключ:

```text
agentId + protocol + agentVersion
```

На основе этого ключа формируется MCP URI:

```text
agent://{agentId}/{protocol}/{agentVersion}
```

`agentCard` хранится как строка и не валидируется компонентом. Обычно это JSON, который MCP server возвращает клиенту как `application/json`.

`AgentEntryAccessRuleSlice` задаёт доступ к карточкам. В текущей реализации MCP-проверка доступа выполняется по `agentId`; поля `agentVersion` и `protocol` в правиле можно указывать в CR, но проверка доступа их не учитывает.

Правило доступа имеет следующую структуру:

```yaml
rules:
  - agentEntry:
      agentId: calc-agent
    accessList:
      - CI33333333
      - "CI33333333,CI00000110"
```

### Формат CN

MCP server получает идентификатор клиента из HTTP header `x-agent-CN`. Текущая реализация ожидает DN-строку с фрагментом `CN=...`:

```text
x-agent-CN: CN=CI33333333,O=TestOrg
x-agent-CN: CN=CI33333333,CI00000110,O=TestOrg
x-agent-CN: O=TestOrg,CN=CI33333333,L=Moscow
```

Значение без `CN=` считается невалидным:

```text
x-agent-CN: CI33333333,O=TestOrg
```

В `accessList` нужно писать только идентификаторы CN, без `CN=`, `O=...` и других DN-полей:

```yaml
accessList:
  - CI33333333
  - "CI33333333,CI00000110"
```

Как сравнивается доступ:

| `accessList` | `x-agent-CN` | Результат |
| --- | --- | --- |
| `CI33333333` | `CN=CI33333333,O=TestOrg` | доступ есть |
| `CI33333333` | `CN=CI33333333,CI00000110,O=TestOrg` | доступ есть |
| `CI33333333,CI00000110` | `CN=CI33333333,CI00000110,O=TestOrg` | доступ есть |
| `CI33333333,CI00000110` | `CN=CI33333333-CI00000110,O=TestOrg` | доступ есть |
| `CI33333333,CI00000110` | `CN=CI33333333,O=TestOrg` | доступа нет |
| `CI33333333,CI00000110` | `CN=CI00000110,O=TestOrg` | доступа нет |

Запись `"CI33333333,CI00000110"` означает: в CN клиента должны присутствовать оба идентификатора. Это не список альтернатив. Для альтернатив используйте две отдельные строки в `accessList`.

При настройке ingress или Envoy важно передавать в RTAR заголовок в формате, который содержит `CN=`. Если прокси передаёт только значение `CI33333333`, MCP server не сможет извлечь CN.

---

## Примеры CRD

Пример AgentEntry:

```yaml
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntry
metadata:
  name: weather-agent
  namespace: a2a-server
spec:
  name: Weather Agent
  description: Агент прогноза погоды
  agentId: weather-agent
  agentVersion: v1
  protocol: A2A
  transport:
    type: REST
    host: weather-agent.a2a-server.svc.cluster.local
    port: 8080
    basePath: /api/v1
  agentCard: '{"name":"weather-agent","version":"v1","capabilities":["forecast","current"]}'
```

Правило доступа к нему:

```yaml
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntryAccessRuleSlice
metadata:
  name: weather-rules
  namespace: a2a-server
spec:
  rules:
    - agentEntry:
        agentId: weather-agent
      accessList:
        - CI11111111
```

Пример правила с составным CN для агента:

```yaml
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntry
metadata:
  name: calc-agent
  namespace: a2a-server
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
---
apiVersion: ai.synapse.sber/v1alpha2
kind: AgentEntryAccessRuleSlice
metadata:
  name: calc-rules
  namespace: a2a-server
spec:
  rules:
    - agentEntry:
        agentId: calc-agent
      accessList:
        - "CI33333333,CI00000110"
```

После обработки контроллером у ресурсов должен быть `status.phase: Stored`. В случае ошибки устанавливается статус `Failed`

---

## MCP API компонента

MCP server доступен по HTTP endpoint `/mcp` на адресе из `mcp.addr`. В Helm-чарте Service по умолчанию называется:

```text
runtime-agent-registry-mcp-service
```

Компонент публикует только `AgentEntry` как MCP resources. `AgentEntryAccessRuleSlice` не возвращается внешним клиентам и используется только для проверки доступа.

### initialize

```bash
curl -v -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"demo","version":"1.0"}}}'
```

Ответ содержит MCP session id в заголовке `Mcp-Session-Id`. Его нужно передавать в следующих запросах.

### resources/list

Возвращает только те карточки, к которым у клиента есть доступ:

```bash
curl -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":2,"method":"resources/list","params":{}}'
```

Пример URI в ответе:

```text
agent://weather-agent/A2A/v1
```

Если заголовок `x-agent-CN` отсутствует или не содержит `CN=`, список будет пустым.

### resources/read

Читает `spec.agentCard` по URI:

```bash
curl -X POST http://localhost:8090/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Session-Id: $SESSION" \
  -H "x-agent-CN: CN=CI11111111,O=TestOrg" \
  -d '{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"agent://weather-agent/A2A/v1"}}'
```

Успешный ответ содержит:

```json
{
  "contents": [
    {
      "uri": "agent://weather-agent/A2A/v1",
      "mimeType": "application/json",
      "text": "{\"name\":\"weather-agent\",\"version\":\"v1\"}"
    }
  ]
}
```

Если доступ запрещён, MCP-сервер возвращает ошибку. Если карточка удалена или правило доступа удалено, изменение отражается в ответах после следующей успешной реконсиляции.
