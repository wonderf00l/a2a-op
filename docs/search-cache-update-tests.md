# Search Cache Update Tests

## Обзор

Добавлены тесты для проверки корректного обновления поисковых кешей (token index) при изменении description агента через метод `UpsertAgent`.

## Файл тестов

`internal/search/upsert_cache_update_test.go`

## Тесты

### TestUpsertUpdatesSearchCacheForDescription

**Цель**: Проверить что при обновлении description агента через `UpsertAgent`, token index корректно обновляется.

**Проверяемые сценарии**:
1. **Начальное состояние**: Агент с description "Кредитный скоринг клиента" добавлен в индекс
   - Поиск по "кредитный" → агент найден ✓
   - Поиск по "недвижимость" → агент НЕ найден ✓

2. **После обновления**: Description изменён на "Оценка недвижимости клиента"
   - Поиск по "недвижимость" → агент найден ✓ (новый токен добавлен)
   - Поиск по "кредитный" → агент НЕ найден ✓ (старый токен удалён)
   - Поиск по "клиента" → агент найден ✓ (общий токен остался)

**Результат**: Подтверждает что старые токены удаляются из индекса, новые добавляются.

---

### TestUpsertUpdatesSearchRankingForDescription

**Цель**: Проверить что при обновлении description, ранжирование результатов поиска отражает новое содержимое.

**Проверяемые сценарии**:
1. **Начальное состояние**: Агент с description "Кредитный скоринг клиента" (не содержит "недвижимость")
   - Поиск по "недвижимость" → агент отсутствует в результатах ✓

2. **После обновления**: Description изменён на "Оценка недвижимости и ипотека"
   - Поиск по "недвижимость" → агент найден с высоким score ✓
   - Агент имеет matched tokens из обновлённого description ✓

**Результат**: Подтверждает что обновление description влияет на ранжирование - агенты с релевантным содержимым получают более высокий ранг.

## Проверяемая функциональность

Тесты проверяют реализацию в `internal/search/search.go:196-273` (метод `UpsertAgent`), которая:

1. Удаляет старые записи из индексов перед вставкой новых:
   ```go
   // Remove old index entries before inserting new ones
   if old, ok := s.agents[id]; ok {
       // удаление из skills, tags, tokenIndex
   }
   ```

2. Создаёт новый searchable document с обновлённым содержимым:
   ```go
   rec.Document = buildSearchableDocument(rec, s.config)
   ```

3. Обновляет token index с новыми токенами:
   ```go
   for token := range rec.Document.Tokens {
       if s.tokenIndex[token] == nil {
           s.tokenIndex[token] = make(map[string]struct{})
       }
       s.tokenIndex[token][id] = struct{}{}
   }
   ```

## Запуск тестов

```bash
# Запуск только новых тестов
go test -v -run TestUpsertUpdatesSearchCache ./internal/search/

# Запуск всех тестов search пакета
go test -v ./internal/search/

# С проверкой race conditions
go test -race ./internal/search/
```

## Связанные тесты

- `TestUpsertUpdate` - проверяет обновление skills/tags индексов через Terms API
- `TestConcurrentAccess` - проверяет потокобезопасность при параллельных операциях
- `TestDeleteAgent` - проверяет полное удаление агента из всех индексов
