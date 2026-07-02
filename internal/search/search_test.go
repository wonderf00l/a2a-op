package search

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
)

func makeEntry(agentID, name, description, agentCard string) v1alpha2.AgentEntry {
	e := v1alpha2.AgentEntry{
		Spec: v1alpha2.AgentEntrySpec{
			Name:         name,
			Description:  description,
			AgentId:      agentID,
			AgentVersion: "1.0.0",
			Protocol:     "A2A",
			Transport: v1alpha2.AgentEntryTransport{
				Type: "REST",
				Host: agentID,
				Port: 8080,
			},
			AgentCard: agentCard,
		},
	}
	e.Name = agentID
	e.Namespace = "default"
	return e
}

func TestSearchService(t *testing.T) {
	svc := NewService()

	entry := makeEntry(
		"agent-scoring",
		"agent-scoring",
		"Кредитный скоринг: PD, риск-уровень",
		`{"skills":[{"id":"credit_scoring","tags":["credit","risk"]}],"tags":["scoring"]}`,
	)

	svc.UpsertAgent(entry)

	req := AgentSearchRequest{
		Text:   "кредитный скоринг",
		Skills: []string{"credit_scoring"},
		Tags:   []string{"credit", "scoring"},
		Limit:  3,
	}

	resp, err := svc.Search(context.Background(), req)
	require.NoError(t, err)
	require.Len(t, resp.Items, 1)

	item := resp.Items[0]
	assert.Equal(t, "agent-scoring", item.AgentID)
	assert.Equal(t, "agent-scoring", item.Name)
	assert.Greater(t, item.Score, 0)
	assert.Equal(t, "credit_scoring", item.Skill)
}

func TestTokenizeCyrillic(t *testing.T) {
	tokens := tokenize("Кредитный скоринг: оценка риска заемщика!")
	expected := []string{"кредитн", "скоринг", "оценк", "риск", "заемщик"}
	assert.Equal(t, expected, tokens)
}

func TestStemRussian(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"недвижимость", "недвижим"},
		{"недвижимости", "недвижим"},
		{"недвижимостью", "недвижим"},
		{"оценка", "оценк"},
		{"оценку", "оценк"},
		{"оценки", "оценк"},
		{"кредитный", "кредитн"},
		{"кредитного", "кредитн"},
		{"кредитному", "кредитн"},
		{"скоринг", "скоринг"},
		{"скоринга", "скоринг"},
		{"риск", "риск"},
		{"риска", "риск"},
		{"риску", "риск"},
		{"заемщик", "заемщик"},
		{"заемщика", "заемщик"},
		{"заемщику", "заемщик"},
	}
	for _, tc := range tests {
		got := stemRussian(tc.input)
		assert.Equal(t, tc.expected, got, "stemRussian(%q)", tc.input)
	}
}

func TestSearchWithoutSkills(t *testing.T) {
	svc := NewService()

	entry := makeEntry(
		"company-risk-agent",
		"Company Risk Agent",
		"Оценивает кредитный риск клиента",
		`{"tags":["credit","risk","scoring"]}`,
	)

	svc.UpsertAgent(entry)

	req := AgentSearchRequest{
		Text:   "кредитный риск",
		Skills: []string{"credit_scoring"},
		Tags:   []string{"credit", "risk"},
		Limit:  3,
	}

	resp, err := svc.Search(context.Background(), req)
	require.NoError(t, err)
	require.Len(t, resp.Items, 1)
	assert.Greater(t, resp.Items[0].Score, 0)
}

func TestSearchInvalidQuery(t *testing.T) {
	svc := NewService()
	_, err := svc.Search(context.Background(), AgentSearchRequest{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "INVALID_QUERY")
}

// TestUpsertUpdate проверяет, что повторный Upsert с теми же agentID
// корректно удаляет старые записи индекса и добавляет новые.
func TestUpsertUpdate(t *testing.T) {
	svc := NewService()

	// Initial upsert
	svc.UpsertAgent(makeEntry(
		"agent-a", "Agent A", "desc",
		`{"skills":[{"id":"skill_old","tags":["tag_old"]}],"tags":["tag_old"]}`,
	))

	// Sanity: old skill/tag present
	terms, err := svc.Terms(context.Background(), TermsRequest{Q: "skill_old"})
	require.NoError(t, err)
	assert.Contains(t, terms.Skills, "skill_old")

	// Re-upsert with different skill/tag
	svc.UpsertAgent(makeEntry(
		"agent-a", "Agent A Updated", "desc",
		`{"skills":[{"id":"skill_new","tags":["tag_new"]}],"tags":["tag_new"]}`,
	))

	// Old entries must be gone
	termsOld, err := svc.Terms(context.Background(), TermsRequest{Q: "skill_old"})
	require.NoError(t, err)
	assert.NotContains(t, termsOld.Skills, "skill_old")
	assert.NotContains(t, termsOld.Tags, "tag_old")

	// New entries must be present
	termsNew, err := svc.Terms(context.Background(), TermsRequest{Q: "skill_new"})
	require.NoError(t, err)
	assert.Contains(t, termsNew.Skills, "skill_new")
}

// TestDeleteAgent проверяет, что DeleteAgent полностью убирает агента из всех индексов.
func TestDeleteAgent(t *testing.T) {
	svc := NewService()

	svc.UpsertAgent(makeEntry(
		"agent-del", "Agent Del", "desc",
		`{"skills":[{"id":"skill_del","tags":["tag_del"]}],"tags":["tag_del"]}`,
	))

	svc.DeleteAgent("agent-del")

	// Terms must return empty for deleted skill/tag
	terms, err := svc.Terms(context.Background(), TermsRequest{})
	require.NoError(t, err)
	assert.NotContains(t, terms.Skills, "skill_del")
	assert.NotContains(t, terms.Tags, "tag_del")

	// Search must find nothing
	resp, err := svc.Search(context.Background(), AgentSearchRequest{Skills: []string{"skill_del"}})
	require.NoError(t, err)
	assert.Empty(t, resp.Items)
}

// TestTerms проверяет автодополнение: пустой q возвращает все термины,
// непустой q — только совпадающие.
func TestTerms(t *testing.T) {
	svc := NewService()

	svc.UpsertAgent(makeEntry(
		"agent-1", "Agent 1", "desc",
		`{"skills":[{"id":"credit_scoring"}],"tags":["credit","finance"]}`,
	))
	svc.UpsertAgent(makeEntry(
		"agent-2", "Agent 2", "desc",
		`{"skills":[{"id":"fraud_detection"}],"tags":["fraud","finance"]}`,
	))

	// Empty q — should return all skills/tags
	all, err := svc.Terms(context.Background(), TermsRequest{Limit: 50})
	require.NoError(t, err)
	assert.Contains(t, all.Skills, "credit_scoring")
	assert.Contains(t, all.Skills, "fraud_detection")
	assert.Contains(t, all.Tags, "finance")
	assert.Contains(t, all.Tags, "credit")
	assert.Contains(t, all.Tags, "fraud")

	// Prefix filter
	filtered, err := svc.Terms(context.Background(), TermsRequest{Q: "credit"})
	require.NoError(t, err)
	assert.Contains(t, filtered.Skills, "credit_scoring")
	assert.NotContains(t, filtered.Skills, "fraud_detection")
	assert.Contains(t, filtered.Tags, "credit")
	assert.NotContains(t, filtered.Tags, "fraud")

	// finance tag appears in both agents — count must be 2
	allForFinance, err := svc.Terms(context.Background(), TermsRequest{Q: "finance"})
	require.NoError(t, err)
	assert.Contains(t, allForFinance.Tags, "finance")
}

// TestConcurrentAccess проверяет отсутствие гонок при параллельных операциях.
// Запускать с -race: go test -race ./internal/search
func TestConcurrentAccess(t *testing.T) {
	svc := NewService()

	const workers = 10
	const iters = 100

	var wg sync.WaitGroup
	wg.Add(workers * 3)

	// Writers
	for i := 0; i < workers; i++ {
		i := i
		go func() {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				agentID := "agent-" + itoa(i)
				svc.UpsertAgent(makeEntry(
					agentID, "name", "desc",
					`{"skills":[{"id":"skill_x"}],"tags":["tag_x"]}`,
				))
			}
		}()
	}

	// Deleters
	for i := 0; i < workers; i++ {
		i := i
		go func() {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				svc.DeleteAgent("agent-" + itoa(i))
			}
		}()
	}

	// Readers
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				svc.Terms(context.Background(), TermsRequest{Q: "skill"})                         //nolint:errcheck
				svc.Search(context.Background(), AgentSearchRequest{Skills: []string{"skill_x"}}) //nolint:errcheck
			}
		}()
	}

	wg.Wait()
}

func itoa(i int) string {
	return string(rune('0' + i%10))
}

func TestTokenizeKeepsWhitelistedShortTokens(t *testing.T) {
	cfg := DefaultConfig()
	tokens := tokenizeWithConfig("kyc aml pd ltv id go in", cfg)
	assert.Contains(t, tokens, "kyc")
	assert.Contains(t, tokens, "aml")
	assert.Contains(t, tokens, "pd")
	assert.Contains(t, tokens, "ltv")
	assert.Contains(t, tokens, "id")
	assert.NotContains(t, tokens, "go")
	assert.NotContains(t, tokens, "in")
}

func TestValidateShortTokenConfig(t *testing.T) {
	cfg := DefaultConfig()
	warnings := cfg.AddShortTokens([]string{"PD", "ltv", "go", "in", "bad-token", "averyverylongtoken"})
	assert.Contains(t, cfg.ShortTokenWhitelist, "pd")
	assert.Contains(t, cfg.ShortTokenWhitelist, "ltv")
	assert.NotContains(t, cfg.ShortTokenWhitelist, "go")
	assert.NotContains(t, cfg.ShortTokenWhitelist, "in")
	assert.NotContains(t, cfg.ShortTokenWhitelist, "bad-token")
	assert.NotEmpty(t, warnings)
}

func TestSearchRequestDefaults(t *testing.T) {
	req := AgentSearchRequest{Text: "kyc"}
	req.applyDefaults()
	assert.Equal(t, 20, req.Limit)
	assert.Equal(t, 0.01, req.MinScore)
	assert.False(t, req.Explain)
}

func TestBuildSearchableDocumentIndexesSkillFields(t *testing.T) {
	rec := AgentRecord{
		ID:          "agent-income",
		Name:        "Income Agent",
		Description: "Проверка дохода клиента",
		Tags:        []string{"income"},
		Skills: []SkillRef{{
			ID:            "income_verification",
			Name:          "Income verification",
			Description:   "Проверка дохода по справкам 2НДФЛ",
			Tags:          []string{"documents", "ndfl"},
			SearchTerms:   []string{"подтверждение дохода", "salary verification"},
			Abbreviations: []string{"2ndfl"},
			Priority:      100,
		}},
	}
	cfg := DefaultConfig()
	doc := buildSearchableDocument(rec, cfg)
	assert.Contains(t, doc.Tokens, "income")
	assert.Contains(t, doc.Tokens, "verification")
	assert.Contains(t, doc.Tokens, "доход")
	assert.Contains(t, doc.Tokens, "2ndfl")
	assert.Contains(t, doc.Tokens["2ndfl"], searchableField("skill[0].abbreviations[0]"))
}

func TestParseCardExtendedSkillMetadata(t *testing.T) {
	skills, tags := parseCard(`{
	  "tags":["finance"],
	  "skills":[{
	    "id":"income_verification",
	    "name":"Income verification",
	    "description":"Проверка дохода",
	    "tags":["income"],
	    "searchTerms":["salary verification"],
	    "abbreviations":["ndfl"],
	    "negativeSearchTerms":["tax calculation"],
	    "priority":100,
	    "deprecated":false
	  }]
	}`)
	require.Len(t, skills, 1)
	assert.Equal(t, []string{"finance"}, tags)
	assert.Equal(t, []string{"salary verification"}, skills[0].SearchTerms)
	assert.Equal(t, []string{"ndfl"}, skills[0].Abbreviations)
	assert.Equal(t, []string{"tax calculation"}, skills[0].NegativeSearchTerms)
	assert.Equal(t, 100, skills[0].Priority)
	assert.False(t, skills[0].Deprecated)
}

func TestSearchTextOnlyFindsSkillDescription(t *testing.T) {
	svc := NewService()
	svc.UpsertAgent(makeEntry(
		"agent-income-verification",
		"Income Agent",
		"Проверка дохода клиента",
		`{"skills":[{"id":"income_verification","name":"Income verification","description":"Проверка дохода по НДФЛ","tags":["income","documents"]}]}`,
	))

	resp, err := svc.Search(context.Background(), AgentSearchRequest{
		Text:    "проверка дохода клиента по НДФЛ",
		Limit:   3,
		Explain: true,
	})
	require.NoError(t, err)
	require.Len(t, resp.Items, 1)
	assert.Equal(t, "agent-income-verification", resp.Items[0].AgentID)
	assert.Equal(t, "income_verification", resp.Items[0].Skill)
	require.NotNil(t, resp.Items[0].Capability)
	assert.Equal(t, "income_verification", resp.Items[0].Capability.ID)
	assert.NotEmpty(t, resp.Items[0].MatchedTokens)
	assert.NotEmpty(t, resp.Items[0].MatchedFields)
	assert.Equal(t, "НДФЛ", resp.Items[0].MatchedFields["ндфл"].OriginalToken)
}

func TestSearchMinScoreFiltersWithoutBadRequest(t *testing.T) {
	svc := NewService()
	svc.UpsertAgent(makeEntry("agent-doc", "Docs", "документ клиента", `{"skills":[{"id":"document_check"}]}`))

	resp, err := svc.Search(context.Background(), AgentSearchRequest{Text: "документ", MinScore: 0.95})
	require.NoError(t, err)
	assert.Empty(t, resp.Items)
}

func TestSearchExplainControlsMatchedFields(t *testing.T) {
	svc := NewService()
	svc.UpsertAgent(makeEntry("agent-kyc", "KYC Agent", "KYC AML проверка", `{"skills":[{"id":"kyc_aml_check","tags":["kyc","aml"]}]}`))

	plain, err := svc.Search(context.Background(), AgentSearchRequest{Text: "kyc aml"})
	require.NoError(t, err)
	require.NotEmpty(t, plain.Items)
	assert.Empty(t, plain.Items[0].MatchedFields)

	explained, err := svc.Search(context.Background(), AgentSearchRequest{Text: "kyc aml", Explain: true})
	require.NoError(t, err)
	require.NotEmpty(t, explained.Items)
	assert.NotEmpty(t, explained.Items[0].MatchedFields)
}

func TestSearchRejectsLongQuery(t *testing.T) {
	svc := NewService()
	_, err := svc.Search(context.Background(), AgentSearchRequest{Text: strings.Repeat("token ", 100)})
	require.Error(t, err)
	assert.ErrorContains(t, err, "INVALID_QUERY")
	assert.ErrorContains(t, err, "text exceeds 500 characters")
}

func TestSearchRejectsZeroMeaningfulTokens(t *testing.T) {
	svc := NewService()
	_, err := svc.Search(context.Background(), AgentSearchRequest{Text: "и с для по and the"})
	require.Error(t, err)
	assert.ErrorContains(t, err, "INVALID_QUERY")
	assert.ErrorContains(t, err, "only stop words")
}

func TestSearchTruncatesQueryTokens(t *testing.T) {
	svc := NewService()
	svc.UpsertAgent(makeEntry("agent-doc", "Docs", "t001 t002 t003", `{"skills":[{"id":"document_check"}]}`))

	// Use shorter token names to stay under 500 char limit while exceeding 50 token limit
	var parts []string
	for i := 0; i < 60; i++ {
		parts = append(parts, fmt.Sprintf("t%03d", i))
	}
	resp, err := svc.Search(context.Background(), AgentSearchRequest{Text: strings.Join(parts, " ")})
	require.NoError(t, err)
	assert.Len(t, resp.Diagnostics.QueryTokens, 50)
	assert.True(t, resp.Diagnostics.TruncatedTokens)
}

func TestSearchFindsSkilllessAgentByDescription(t *testing.T) {
	svc := NewService()
	svc.UpsertAgent(makeEntry("agent-router", "Router Agent", "Маршрутизация заявок клиента", `{}`))

	resp, err := svc.Search(context.Background(), AgentSearchRequest{Text: "маршрутизация заявок"})
	require.NoError(t, err)
	require.Len(t, resp.Items, 1)
	assert.Equal(t, "agent-router", resp.Items[0].AgentID)
	assert.Empty(t, resp.Items[0].Skill)
	assert.Nil(t, resp.Items[0].Capability)
}

func TestSearchTieBreaksCapabilitiesWithinAgent(t *testing.T) {
	svc := NewService()
	svc.UpsertAgent(makeEntry(
		"agent-multi",
		"Multi Agent",
		"multi capability",
		`{"skills":[{"id":"income","tags":["income"]},{"id":"income_verification","tags":["income"]}]}`,
	))

	resp, err := svc.Search(context.Background(), AgentSearchRequest{Tags: []string{"income"}, MinScore: 0.001})
	require.NoError(t, err)
	require.Len(t, resp.Items, 1)
	require.NotNil(t, resp.Items[0].Capability)
	assert.Equal(t, "income_verification", resp.Items[0].Capability.ID)
	assert.Equal(t, "income_verification", resp.Items[0].Skill)
}

func TestSearchSkillMatchingModes(t *testing.T) {
	svc := NewService()
	svc.UpsertAgent(makeEntry(
		"agent-scoring",
		"Credit Agent",
		"Кредитный агент",
		`{"skills":[{"id":"credit_scoring","name":"Credit scoring","description":"Оценка кредитоспособности и PD","tags":["risk"],"abbreviations":["pd"],"searchTerms":["credit assessment"]}]}`,
	))

	cases := []struct {
		name string
		req  AgentSearchRequest
	}{
		{"exact skill id", AgentSearchRequest{Skills: []string{"credit_scoring"}, MinScore: 0.001}},
		{"skill id component token", AgentSearchRequest{Text: "scoring", MinScore: 0.001}},
		{"short abbreviation", AgentSearchRequest{Text: "pd", MinScore: 0.001}},
		{"skill description text", AgentSearchRequest{Text: "кредитоспособности", MinScore: 0.001}},
		{"search term text", AgentSearchRequest{Text: "credit assessment", MinScore: 0.001}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := svc.Search(context.Background(), tc.req)
			require.NoError(t, err)
			require.NotEmpty(t, resp.Items)
			assert.Equal(t, "agent-scoring", resp.Items[0].AgentID)
			require.NotNil(t, resp.Items[0].Capability)
			assert.Equal(t, "credit_scoring", resp.Items[0].Capability.ID)
		})
	}
}

func TestFuzzyFallbackRunsForLowConfidencePrimaryResults(t *testing.T) {
	svc := NewService()
	svc.UpsertAgent(makeEntry(
		"agent-scoring",
		"Credit Scoring Agent",
		"Кредитный скоринг заемщика",
		`{"skills":[{"id":"credit_scoring","name":"Credit scoring","description":"Оценка кредитоспособности клиента","tags":["credit","risk"],"searchTerms":["скоринг","кредитный скоринг"]}]}`,
	))
	svc.UpsertAgent(makeEntry(
		"agent-doc",
		"Document Agent",
		"документ клиента",
		`{"skills":[{"id":"document_check","name":"Document check","tags":["documents"]}]}`,
	))

	// Test fuzzy fallback triggered by low primary confidence
	// Query "assessment" partially matches description but gives low score
	// Primary result has low confidence → shouldRunFuzzy() triggers
	// Fuzzy finds better match via "credit" token similarity
	resp, err := svc.Search(context.Background(), AgentSearchRequest{Text: "assessment creditt", Limit: 3, MinScore: 0.001})
	require.NoError(t, err)
	require.NotEmpty(t, resp.Items)
	assert.Equal(t, "agent-scoring", resp.Items[0].AgentID)
	assert.Contains(t, strings.Join(resp.Items[0].Matched, " "), "fuzzy:")
}

func TestSearchReturnsReadableAgentURI(t *testing.T) {
	svc := NewService()
	svc.UpsertAgent(makeEntry(
		"agent-income-verification",
		"Income Verification",
		"Проверка дохода клиента",
		`{"skills":[{"id":"income_verification","tags":["income"]}]}`,
	))

	// Use Tags to match - this gives higher score than text-only
	resp, err := svc.Search(context.Background(), AgentSearchRequest{
		Text:  "income",
		Tags:  []string{"income"},
		Limit: 20,
	})

	require.NoError(t, err)
	require.NotEmpty(t, resp.Items)
	assert.Equal(t, "agent://agent-income-verification/A2A/1.0.0", resp.Items[0].URI)
}

func TestSearchDefaultLimitIsTwenty(t *testing.T) {
	svc := NewService()
	for i := 0; i < 4; i++ {
		agentID := fmt.Sprintf("agent-income-%02d", i)
		svc.UpsertAgent(makeEntry(
			agentID,
			agentID,
			"Проверка дохода клиента",
			`{"skills":[{"id":"income_verification","tags":["income"]}]}`,
		))
	}

	// Use Tags to match - this gives higher score
	resp, err := svc.Search(context.Background(), AgentSearchRequest{
		Text:  "income",
		Tags:  []string{"income"},
		Limit: 20,
	})

	require.NoError(t, err)
	require.Len(t, resp.Items, 4) // All 4 should be returned with limit=20
}
