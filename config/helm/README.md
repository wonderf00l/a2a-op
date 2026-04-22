# Helm чарты: A2A сценарий с Istio

Набор чартов для развёртывания демо-сценария работы MCP сервера через Istio egress/ingress.

## Архитектура

```
[a2a-client namespace]                    [server namespace]
  busybox pod
      |
  Istio sidecar
      |
  istio-egressgateway  ──────────────►  istio-ingressgateway
  (istio-system)                         (istio-system)
                                               |
                                         MCP сервис
                                  (runtime-agent-registry)
```

Трафик из `busybox` перехватывается sidecar'ом, проходит через egress gateway, затем через ingress gateway и попадает на MCP сервер.

---

## Чарты

| Чарт | Namespace | Описание |
|------|-----------|----------|
| [runtime-agent-registry](runtime-agent-registry/) | server ns | Контроллер + MCP сервер |
| [a2a-samples](a2a-samples/) | server ns | Тестовые AgentEntry и AgentEntryAccessRuleSlice CR |
| [istio-ingress](istio-ingress/) | server ns | Istio Gateway + VirtualService → MCP сервис |
| [istio-egress](istio-egress/) | client ns | ServiceEntry + Gateway + DestinationRule + VirtualService |
| [a2a-client](a2a-client/) | client ns | busybox Deployment для отправки запросов |

---

## Ключевые параметры

Единственное значение, которое **должно совпадать** во всех трёх чартах:

```yaml
# istio-egress/values.yaml, istio-ingress/values.yaml, a2a-client/values.yaml
mcpHost: mcp.demo.local   # виртуальный hostname MCP сервера
mcpPort: 8090
```

Имя MCP сервиса в `istio-ingress/values.yaml` зависит от release name контроллера:

```yaml
mcpService:
  name: runtime-agent-registry-mcp-service  # {release-name}-mcp-service
```

---

## Подготовка namespace

Создать namespace'ы (если не существуют) и навесить метку ревизии Istio:

```bash
kubectl create namespace a2a-server --dry-run=client -o yaml | kubectl apply -f -
kubectl label namespace a2a-server istio.io/rev=istio-system --overwrite

kubectl create namespace a2a-client --dry-run=client -o yaml | kubectl apply -f -
kubectl label namespace a2a-client istio.io/rev=istio-system --overwrite
```

Метка `istio.io/rev=istio-system` активирует mutating webhook — без неё sidecar не инжектируется.

---

## Порядок деплоя

```bash
# 1. Server namespace: контроллер (создаёт MCP сервис и CRD)
helm upgrade --install runtime-agent-registry ./runtime-agent-registry \
  -n a2a-server --create-namespace

# 2. Server namespace: тестовые CR объекты (namespace должен быть в watchNamespaces контроллера)
helm upgrade --install a2a-samples ./a2a-samples \
  -n a2a-server

# 3. Server namespace: Istio ingress маршрутизация
helm upgrade --install istio-ingress ./istio-ingress \
  -n a2a-server

# 4. Client namespace: Istio egress маршрутизация
helm upgrade --install istio-egress ./istio-egress \
  -n a2a-client --create-namespace

# 5. Client namespace: клиент
helm upgrade --install a2a-client ./a2a-client \
  -n a2a-client
```

Все команды запускаются из директории `config/helm/`.

---

## Настройка под окружение

Если namespace'ы или имя релиза контроллера отличаются — переопределяем через `--set`:

```bash
# Другие namespace
helm upgrade --install istio-egress ./istio-egress \
  -n my-client-ns \
  --set ingressGateway.host=istio-ingressgateway.istio-system.svc.cluster.local

# Другое release name контроллера (влияет на имя MCP сервиса)
helm upgrade --install istio-ingress ./istio-ingress \
  -n my-server-ns \
  --set mcpService.name=my-release-mcp-service
```

---

## Проверка

```bash
# Убедиться что контроллер обработал CR (phase = Stored)
kubectl get ae,aears -n a2a-server

# Зайти в busybox
kubectl exec -it -n a2a-client deploy/a2a-client -- sh

# Запрос к MCP серверу через egress → ingress (заголовок x-agent-CN = CN из accessList)
curl -s -H "x-agent-CN: CN=busybox-client,O=Demo" http://mcp.demo.local:8090/

# Посмотреть путь трафика в логах egress gateway
kubectl logs -n istio-system deploy/istio-egressgateway | grep mcp.demo.local

# Посмотреть Istio ресурсы
kubectl get serviceentry,gateway,virtualservice,destinationrule -n a2a-client
kubectl get gateway,virtualservice -n a2a-server
```

---

## Удаление

```bash
helm uninstall a2a-client -n a2a-client
helm uninstall istio-egress -n a2a-client
helm uninstall istio-ingress -n a2a-server
helm uninstall a2a-samples -n a2a-server
helm uninstall runtime-agent-registry -n a2a-server

kubectl delete namespace a2a-client
kubectl delete namespace a2a-server
```
