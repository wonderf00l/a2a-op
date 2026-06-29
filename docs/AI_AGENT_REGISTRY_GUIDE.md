# Рекомендации по использованию runtime-agent-registry API для AI-агентов

Этот документ описывает как LLM-агенты должны использовать `/v1/agents/search` API для эффективного поиска агентов.

## Структура ответа API

### Основные поля результата

```json
{
  "items": [
    {
      "agentId": "agent-scoring",
      "name": "agent-scoring",
      "description": "Кредитный скоринг: PD, риск-уровень, факторы",
      "endpoint": "http://agent-scoring.a2a-demo.svc.cluster.local:8082/a2a",
      "score": 96,
      "confidence": "low|medium|high",
      "skill": "credit_scoring",
      "matched": ["tag: scoring", "token: кредитн", "token: скоринг"],
      "matchedTokens": ["scoring", "кредитн", "скоринг"],
      "missingTokens": ["оценк", "заемщик"],
      "capability": {
        "id": "credit_scoring",
        "name": "credit_scoring"
      }
    }
  ],
  "diagnostics": {
    "queryTokens": ["кредитн", "скоринг", "оценк", "заемщик"],
    "zeroResult": false
  }
}
```

## Критически важные правила для LLM

### 1. **ОБЯЗАТЕЛЬНО** вызывать `search_agents` перед включением агента в план

❌ **Неправильно:**
```
// LLM придумывает агента на основе skill name
{
  "stepId": "step-1",
  "selectedAgent": {
    "agentId": "agent-credit-scoring",  // придумано!
    "capabilityId": "credit_scoring"
  }
}
```

✅ **Правильно:**
```
// 1. Сначала search_agents
search_agents(text="кредитный скоринг", skills=["credit_scoring"])
→ {agentId: "agent-scoring", ...}

// 2. Копируем agentId ТОЧНО
{
  "stepId": "step-1",
  "selectedAgent": {
    "agentId": "agent-scoring",  // скопировано из response
    "capabilityId": "credit_scoring"
  }
}
```

### 2. Копировать `agentId` ТОЧНО из результатов search

**Правило:** `selectedAgent.agentId` ДОЛЖЕН быть скопирован **побайтово** из `items[0].agentId` без изменений.

❌ **Запрещено:**
- Модифицировать: `"agent-scoring"` → `"agent-credit-scoring"`
- Выводить из skill: `"credit_scoring"` → `"agent-credit-scoring"`
- Нормализовать: `"agent-scoring"` → `"AGENT-SCORING"`
- Переводить: `"agent-scoring"` → `"агент-скоринг"`

✅ **Правильно:**
```python
result = search_agents(...)
agent_id = result["items"][0]["agentId"]  # "agent-scoring"
# Использовать agent_id как есть
```

### 3. Использовать `matched`, `matchedTokens`, `missingTokens` для принятия решений

**Назначение полей:**

- `matched` — человеко-читаемое объяснение почему агент совпал
- `matchedTokens` — список совпавших токенов для анализа
- `missingTokens` — токены из запроса которые не найдены в агенте

**Примеры использования:**

#### Пример 1: Достаточно совпадений
```json
{
  "agentId": "agent-scoring",
  "confidence": "low",
  "matchedTokens": ["risk", "scoring", "кредитн", "скоринг", "риск"],  // 5 из 7
  "missingTokens": ["оценк", "заемщик"]  // только 2
}
```
**Решение:** Агент подходит — 71% токенов совпали, skill точный → использовать без get_terms.

#### Пример 2: Мало совпадений
```json
{
  "agentId": "agent-income-verification",
  "confidence": "low",
  "matchedTokens": ["income", "доход", "проверк"],  // 3 из 7
  "missingTokens": ["клиент", "потребительск", "кредит", "2ндфл"]  // 4
}
```
**Решение:** Нужно улучшить → вызвать `get_terms(q="income")` → повторить search с точным skill ID.

### 4. Когда вызывать `get_terms`

**Вызывать get_terms когда:**
- ✅ `search_agents` вернул `confidence="low"` И мало `matchedTokens`
- ✅ `diagnostics.zeroResult=true`
- ✅ Нужна disambiguация между несколькими возможными skills

**НЕ вызывать get_terms когда:**
- ❌ `confidence="medium"` или `"high"`
- ❌ `confidence="low"` но много `matchedTokens` (>60%)
- ❌ Уже получен точный skill ID в предыдущем get_terms

**Пример правильного использования:**

```
Итерация 1:
search_agents(text="проверка дохода клиента")
→ confidence="low", matchedTokens=3, missingTokens=4

Итерация 2:
get_terms(q="income")
→ {skills: ["income_verification"], tags: ["income"]}

Итерация 3:
search_agents(text="проверка дохода клиента", skills=["income_verification"])
→ confidence="medium" ✅
```

### 5. Интерпретация `confidence`

| Confidence | Score | Рекомендация |
|------------|-------|--------------|
| `high` | >200 | Использовать сразу |
| `medium` | 100-200 | Использовать, get_terms не нужен |
| `low` | <100 | Проверить matchedTokens, возможно нужен get_terms |

**Важно:** `confidence="low"` с большим количеством `matchedTokens` (>60%) часто означает правильного агента — просто query был слишком многословным.

### 6. Использование `capability.id`

**Правило:** Для `selectedAgent.capabilityId` использовать `items[0].capability.id` когда он присутствует, fallback на `items[0].skill` только если `capability` отсутствует.

```python
result = search_agents(...)
agent = result["items"][0]

# Правильно
capability_id = agent.get("capability", {}).get("id") or agent.get("skill")
```

## Типичные ошибки

### Ошибка 1: Галлюцинация имён агентов

❌ **Проблема:**
```
LLM видит: skill="credit_scoring"
LLM придумывает: agentId="agent-credit-scoring"
Реальное имя: "agent-scoring"
→ Агент не найден, fallback
```

✅ **Решение:** Всегда вызывать `search_agents` и копировать `agentId` точно.

### Ошибка 2: Пропуск search_agents

❌ **Проблема:**
```
LLM знает что нужен credit_scoring
LLM создаёт план без вызова search_agents
→ Придумывает agentId на основе skill name
```

✅ **Решение:** Добавить в промпт: "You MUST call search_agents for EVERY step before including it in the final plan."

### Ошибка 3: Лишние вызовы get_terms

❌ **Проблема:**
```
search_agents → confidence="medium"
LLM вызывает get_terms  // не нужен!
```

✅ **Решение:** Использовать get_terms только при `confidence="low"` И малом количестве `matchedTokens`.

## Пример полного workflow

```
User: "Нужен кредитный скоринг"

LLM: Итерация 1
→ search_agents(text="кредитный скоринг оценка риска", tags=["credit","scoring","risk"])
← {agentId: "agent-scoring", confidence: "low", matchedTokens: 5/7}

LLM: Анализирует
- matchedTokens: 71% совпадений
- skill: "credit_scoring" точно совпадает
- Решение: агент правильный, get_terms не нужен

LLM: Итерация 2
→ Создаёт план:
{
  "steps": [{
    "stepId": "step-1",
    "selectedAgent": {
      "agentId": "agent-scoring",  // скопирован точно
      "capabilityId": "credit_scoring",
      "endpoint": "http://agent-scoring.a2a-demo.svc.cluster.local:8082/a2a"
    }
  }]
}
```

## Чеклист для разработчиков LLM-промптов

- [ ] Промпт требует обязательный вызов `search_agents` для каждого step
- [ ] Промпт запрещает модификацию `agentId` из результатов search
- [ ] Промпт объясняет как использовать `matchedTokens` и `missingTokens`
- [ ] Промпт определяет когда вызывать `get_terms` (только при low confidence + мало matches)
- [ ] Промпт показывает примеры правильного копирования `agentId`
- [ ] Тесты проверяют что LLM не галлюцинирует имена агентов

## Метрики качества

**Хорошие показатели:**
- `search_agents` вызывается для 100% steps в плане
- 0% случаев "selected capability missing, falling back"
- Среднее количество итераций планирования: 3-5
- `get_terms` вызывается только при необходимости (<30% cases)

**Плохие показатели:**
- >0% fallback на skill-based search в execution
- >7 итераций планирования
- `get_terms` вызывается для каждого step (избыточно)

## См. также

- [Search API Reference](./API_REFERENCE.md)
- [Ranking Algorithm](./RANKING_ALGORITHM.md)
- [Fuzzy Matching](./FUZZY_MATCHING.md)

## Bounded Low-Confidence Fallback

Use search first for every step. Search returns ranked candidates and each item includes `uri` for reading a full AgentCard only when fallback is needed.

### Retry vs Card Analysis

- Use the search result directly when confidence is `high` or `medium`.
- Retry `search_agents` once when confidence is `low` and `missingTokens` is non-empty.
- Use `read_agent_card({"uri": item.uri})` when retry did not improve confidence.
- Use `read_agent_card({"uri": item.uri})` immediately when confidence is `low` and `missingTokens` is empty.
- Do not use card fallback for `diagnostics.zeroResult=true`; simplify the search or report no agent.

### Bounded Rules

- Read only URIs that came from `search_agents` results.
- Read at most 5 unique card URIs total across all low-confidence steps.
- De-duplicate URIs before reading.
- Prioritize required steps over optional steps.
- Cached rereads are free.
- Do not call raw MCP `resources.read` from an LLM prompt; intake2 exposes `read_agent_card`.
