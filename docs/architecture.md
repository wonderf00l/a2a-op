# Architecture: A2A K8s Controller

## Обзор

K8s контроллер на Go, который подписывается на кастомные CRD ресурсы A2A и хранит их
в публичном кеше (in-memory MVP → Redis в будущем). Кеш доступен другим Go пакетам
через интерфейс репозитория. В том же процессе поднимается MCP сервер, который
выставляет AgentEntry как MCP resources и проверяет права доступа через AccessRuleSlice.

---

## Стек

- Go 1.25
- kubebuilder v4 (go/v4 plugin)
- controller-runtime v0.23.1
- controller-gen v0.20.1
- zerolog (`github.com/rs/zerolog`) — логирование
- zerologr (`github.com/go-logr/zerologr`) — адаптер zerolog → logr для controller-runtime
- uber/mock (`go.uber.org/mock`) — моки в тестах
- group: `ai.synapse.sber`, version: `v1alpha2`

---

## CRD ресурсы

### 1. AgentEntry

Определение карточки агента и интерфейса обращения к нему.

**Обязательные поля spec:** `name`, `description`, `agentId`, `agentVersion`, `protocol`, `transport`, `agentCard`

**Структура:**

```
spec:
  name: string                        # имя агента
  description: string                 # описание
  agentId: string                     # идентификатор агента (КЭ в ПАО)
  agentVersion: string                # версия агента
  protocol: enum[A2A, ACP, LAP]       # протокол взаимодействия (сейчас только A2A)
  transport:
    type: enum[REST, JSONRPC, gRPC]   # прикладной протокол транспорта
    host: string                      # хост агента
    port: int32 (1-65535)             # порт агента
    basePath: string                  # (опц.) базовый HTTP путь
  exportTo: []string                  # (опц.) список namespace для экспорта; "." = текущий namespace
  agentCard: string                   # JSON карточка агента (передаётся другим агентам)
                                      # TODO: валидация содержимого — бизнес-логика будет позже
```

**Удалено:** поле `visibilityPolicy.accessList` — deprecated, управление доступом вынесено в AgentEntryAccessRuleSlice.

**Status:**

```
status:
  phase: enum[Stored, Failed]
  message: string        # описание ошибки при Failed, пусто при Stored
  observedGeneration: int64
```

**Printer columns:** AgentId, Version, Protocol, Phase, Age

---

### 2. AgentEntryAccessRuleSlice

Политика доступа к агентским карточкам. Один ресурс содержит несколько правил.

**Обязательные поля spec:** `rules`

**Структура:**

```
spec:
  exportTo: []string     # (опц.) список namespace для экспорта
  rules:                 # минимум 1 элемент
    - agentEntry:
        agentId: string                # обязательно
        agentVersion: string           # (опц.) фильтр по версии
        protocol: enum[A2A, ACP, LAP]  # (опц.) фильтр по протоколу
      accessList: []string             # минимум 1 элемент; список идентификаторов клиентов
                                       # формат элемента: произвольная строка, не парсится
```

**Status:** аналогично AgentEntry — `phase`, `message`, `observedGeneration`

**Printer columns:** Phase, Age

---

## Go Types (api/v1alpha2/)

Файлы создаются вручную, CRD YAML генерируется из них через `make manifests`.

```
api/v1alpha2/
├── groupversion_info.go                    # GroupVersion, SchemeBuilder, init()
├── agententry_types.go                     # AgentEntry, AgentEntrySpec, AgentEntryTransport,
│                                           # AgentEntryStatus, AgentEntryPhase, AgentEntryList
└── agententryaccessruleslice_types.go      # AgentEntryAccessRuleSlice и связанные типы
```

После изменений в types.go обязательно:

```bash
make generate   # → zz_generated.deepcopy.go
make manifests  # → config/crd/bases/*.yaml
```

---

## Конфигурация контроллера

Единый механизм для локального запуска и деплоя в k8s.

| Среда | Источник конфигурации |
|---|---|
| Локально | YAML/JSON файл, путь через флаг `--config` |
| В k8s | ConfigMap, монтируется в pod как файл, путь через `--config` |

**Параметры конфигурации:**

| Параметр | Тип | Описание |
|---|---|---|
| `watchNamespaces` | []string | Список системных namespaces для watch |
| `metricsAddr` | string | Адрес metrics endpoint |
| `healthAddr` | string | Адрес health probe endpoint |
| `mcpAddr` | string | Адрес MCP сервера (например `:8090`) |

Конфигурация загружается в `internal/config/` при старте. Контроллер не читает env
переменные напрямую — только через конфиг-объект.

---

## Repository Layer

### Структура пакетов

```
internal/repository/
├── agententry/
│   ├── repository.go      # interface Reader + interface Repository
│   └── inmemory.go        # type InMemory — реализует Repository
└── accessrule/
    ├── repository.go      # interface Reader + interface Repository
    └── inmemory.go        # type InMemory — реализует Repository
```

### Интерфейсы

Два уровня для разделения прав доступа: контроллер получает `Repository` (полный доступ),
MCP сервер получает только `Reader` (только чтение).

```go
// agententry/repository.go

// Reader — read-only интерфейс для MCP сервера
type Reader interface {
    Get(ctx context.Context, key string) (*v1alpha2.AgentEntry, error)
    List(ctx context.Context) ([]*v1alpha2.AgentEntry, error)
}

// Repository — полный интерфейс для контроллера
type Repository interface {
    Reader
    Upsert(ctx context.Context, key string, entry *v1alpha2.AgentEntry) error
    Delete(ctx context.Context, key string) error
}
```

```go
// accessrule/repository.go

// Reader — read-only интерфейс для MCP сервера (проверка доступа)
type Reader interface {
    Get(ctx context.Context, key string) (*v1alpha2.AgentEntryAccessRuleSlice, error)
    List(ctx context.Context) ([]*v1alpha2.AgentEntryAccessRuleSlice, error)
}

// Repository — полный интерфейс для контроллера
type Repository interface {
    Reader
    Upsert(ctx context.Context, key string, slice *v1alpha2.AgentEntryAccessRuleSlice) error
    Delete(ctx context.Context, key string) error
}
```

### Ключ

Тип `string`, конкретный формат определяется в reconciler при вызове.

### In-memory реализация

- `InMemory` реализует `Repository` (и автоматически `Reader` через embed)
- Потокобезопасная map с `sync.RWMutex`
- `Delete` никогда не возвращает ошибку (встроенный `delete()` безопасен)
- Корректная заглушка перед Redis реализацией

### Передача зависимостей (cmd/main.go)

Один и тот же `*InMemory` экземпляр передаётся в оба компонента через разные интерфейсы:

```go
agentRepo := agententry.NewInMemory()
accessRepo := accessrule.NewInMemory()

// контроллер получает полный доступ
agentCtrl := controller.NewAgentEntryController(agentRepo)       // agententry.Repository

// MCP сервер получает только чтение
mcpSrv := mcp.NewServer(agentRepo, accessRepo, cfg.MCPAddr)      // agententry.Reader, accessrule.Reader
```

---

## MCP Сервер

### Роль компонентов

| Интерфейс | Роль в MCP |
|---|---|
| `agententry.Reader` | Источник MCP resources — List/Get AgentEntry для выдачи клиентам |
| `accessrule.Reader` | Проверка доступа — не выставляется наружу как MCP resource |

### Логика обработки запроса

```
MCP клиент (агент) отправляет запрос на получение AgentEntry
    ↓
MCP сервер извлекает идентификатор клиента из HTTP header: x-agent-CN
    ↓
Вызов accessrule.Reader.List() → поиск правил где agentEntry.agentId совпадает
    ↓
Проверка: значение x-agent-CN присутствует в accessList найденного правила?
    → Нет: отказ в доступе
    → Да: agententry.Reader.Get() → вернуть AgentEntry клиенту
```

### Идентификация клиента

- HTTP header: `x-agent-CN`
- Содержит Subject CN из клиентского сертификата (КЭ в терминологии ПАО)
- Сопоставляется со значениями в `accessList` правила без парсинга строки

### Структура пакета

```
internal/mcp/
├── server.go      # Server struct, Start(ctx), Ready() <-chan struct{}
├── resources.go   # MCP resources на основе agententry.Reader
└── access.go      # логика проверки доступа через accessrule.Reader + x-agent-CN
```

### Порядок старта процесса

MCP сервер стартует **до** controller manager. Использует паттерн `close(ch)` для
сигнализации готовности (аналогично `elected` channel в controller-runtime):

```go
// cmd/main.go
g, ctx := errgroup.WithContext(signalCtx)

g.Go(func() error {
    return mcpSrv.Start(ctx)  // блокирует до ctx.Done() или ошибки
})

// ждём готовности MCP (порт занят, сервер принимает соединения)
select {
case <-mcpSrv.Ready():
    // MCP готов — стартуем controller manager
case <-ctx.Done():
    return fmt.Errorf("прерван до готовности mcp: %w", ctx.Err())
}

g.Go(func() error {
    return mgr.Start(ctx)
})

return g.Wait()
```

Если MCP не смог занять порт — `Start` вернёт ошибку до вызова `close(ready)`,
errgroup отменит контекст, `select` разблокируется по `ctx.Done()`.

---

## Reconciler Logic

### Watches scope

Контроллер следит за системными namespaces из конфига (`watchNamespaces`).
RBAC: Role + RoleBinding (не ClusterRole).

### AgentEntry Reconciler

```
Reconcile(ctx, req):

1. Получить объект из k8s API
   → Not found: ресурс уже удалён, выйти без ошибки

2. Проверить DeletionTimestamp
   → Установлен (удаление):
       repo.Delete(ctx, key)
       → err != nil: log.Error + return err (requeue)
       → err == nil: return OK

3. Create / Update:
       err = repo.Upsert(ctx, key, &agentEntry)
       → err != nil:
           status.phase = Failed
           status.message = err.Error()
           status.observedGeneration = metadata.Generation
           обновить статус → return err (requeue)
       → err == nil:
           status.phase = Stored
           status.message = ""
           status.observedGeneration = metadata.Generation
           обновить статус → return OK
```

### AgentEntryAccessRuleSlice Reconciler

Идентичная логика, другой репозиторий и тип объекта.

### Важные детали

- `observedGeneration` всегда обновляется вместе со статусом
- При delete статус не обновляется — объект удаляется из etcd
- InMemory repo никогда не вернёт ошибку из Delete — ветка requeue при delete
  является корректным контрактом для будущего Redis, сейчас недостижима
- Reconciler idempotent: Upsert безопасен при повторном вызове

---

## Логирование

- `zerolog.Logger` используется везде — в `controller/`, `repository/`, `mcp/` и `cmd/main.go`
- Передаётся как зависимость через конструктор, не через глобальный логгер
- `zerologr` нужен только для `ctrl.SetLogger` в `cmd/main.go` (controller-runtime использует logr)
- Уровни: `log.Info()`, `log.Debug()`, `log.Trace()`, `log.Error().Err(err).Msg(...)`

```go
// cmd/main.go — инициализация один раз
zl := zerolog.New(os.Stderr).With().Timestamp().Logger()
ctrl.SetLogger(zerologr.New(&zl))  // для controller-runtime

// передача в пакеты
reconciler := controller.NewAgentEntryReconciler(client, zl, repo)
```

---

## Тесты

- Стиль: table-driven, `github.com/stretchr/testify/require`
- Моки: `go.uber.org/mock/gomock` + `mockgen`
- Интеграционные тесты reconciler: envtest

Генерация моков:

```bash
mockgen -source=internal/repository/agententry/repository.go \
        -destination=internal/repository/agententry/mocks/mock_repository.go
mockgen -source=internal/repository/accessrule/repository.go \
        -destination=internal/repository/accessrule/mocks/mock_repository.go
```

---

## Структура проекта

```
.
├── api/
│   └── v1alpha2/
│       ├── groupversion_info.go
│       ├── agententry_types.go
│       └── agententryaccessruleslice_types.go
├── internal/
│   ├── config/
│   │   └── config.go
│   ├── controller/
│   │   ├── agententry_controller.go
│   │   └── agententryaccessruleslice_controller.go
│   ├── repository/
│   │   ├── agententry/
│   │   │   ├── repository.go
│   │   │   ├── inmemory.go
│   │   │   └── mocks/
│   │   └── accessrule/
│   │       ├── repository.go
│   │       ├── inmemory.go
│   │       └── mocks/
│   └── mcp/
│       ├── server.go
│       ├── resources.go
│       └── access.go
├── config/
│   ├── crd/bases/
│   ├── rbac/
│   └── manager/
├── cmd/
│   └── main.go
├── docs/
│   └── architecture.md
├── Makefile
└── go.mod
```

---

## MVP Scope (что НЕ делаем сейчас)

- Redis реализация репозитория (только in-memory)
- Валидация содержимого `agentCard` JSON — TODO
- Обработка `exportTo` логики (храним поле, кросс-namespace логика не реализована)
- Webhook валидация CRD
