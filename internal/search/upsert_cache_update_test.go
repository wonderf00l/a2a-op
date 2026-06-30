package search

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUpsertUpdatesSearchCacheForDescription verifies that when an agent's description
// is updated via UpsertAgent, the search token index is correctly updated:
// - Old tokens that no longer exist in the new description are removed from the index
// - New tokens from the updated description are added to the index
// - Search returns correct results based on the new description
// - Search does NOT return results for tokens that were removed
func TestUpsertUpdatesSearchCacheForDescription(t *testing.T) {
	svc := NewService()

	// Step 1: Insert agent with initial description containing "кредитный скоринг"
	initialCard := `{"skills":[{"id":"scoring_skill","name":"Scoring","tags":["finance"]}]}`
	svc.UpsertAgent(makeEntry(
		"agent-scoring",
		"Scoring Agent",
		"Кредитный скоринг клиента", // contains: кредитн, скоринг, клиент
		initialCard,
	))

	// Step 2: Search for "кредитный" should find the agent
	resp1, err := svc.Search(context.Background(), AgentSearchRequest{
		Text:     "кредитный",
		MinScore: 0.001,
	})
	require.NoError(t, err)
	require.Len(t, resp1.Items, 1, "Should find agent by initial description token 'кредитный'")
	assert.Equal(t, "agent-scoring", resp1.Items[0].AgentID)
	assert.Greater(t, resp1.Items[0].Score, 0)

	// Step 3: Search for "недвижимость" should NOT find the agent (not in description yet)
	resp2, err := svc.Search(context.Background(), AgentSearchRequest{
		Text:     "недвижимость",
		MinScore: 0.001,
	})
	require.NoError(t, err)
	assert.Empty(t, resp2.Items, "Should not find agent by token 'недвижимость' before update")

	// Step 4: Update the agent with new description - replace "кредитный скоринг" with "оценка недвижимости"
	updatedCard := `{"skills":[{"id":"scoring_skill","name":"Scoring","tags":["finance"]}]}`
	svc.UpsertAgent(makeEntry(
		"agent-scoring",
		"Scoring Agent",
		"Оценка недвижимости клиента", // contains: оценк, недвижим, клиент
		updatedCard,
	))

	// Step 5: Search for "недвижимость" should NOW find the agent (new token added to index)
	resp3, err := svc.Search(context.Background(), AgentSearchRequest{
		Text:     "недвижимость",
		MinScore: 0.001,
	})
	require.NoError(t, err)
	require.Len(t, resp3.Items, 1, "Should find agent by updated description token 'недвижимость'")
	assert.Equal(t, "agent-scoring", resp3.Items[0].AgentID)
	assert.Greater(t, resp3.Items[0].Score, 0)

	// Step 6: Search for "кредитный" should NOT find the agent anymore (old token removed from index)
	resp4, err := svc.Search(context.Background(), AgentSearchRequest{
		Text:     "кредитный",
		MinScore: 0.001,
	})
	require.NoError(t, err)
	assert.Empty(t, resp4.Items, "Should not find agent by old token 'кредитный' after description update")

	// Step 7: Verify token "клиент" still works (present in both old and new descriptions)
	resp5, err := svc.Search(context.Background(), AgentSearchRequest{
		Text:     "клиента",
		MinScore: 0.001,
	})
	require.NoError(t, err)
	require.Len(t, resp5.Items, 1, "Should find agent by common token 'клиента' that exists in both versions")
	assert.Equal(t, "agent-scoring", resp5.Items[0].AgentID)
}

// TestUpsertUpdatesSearchRankingForDescription verifies that when description changes,
// the search ranking reflects the new content - tokens from the new description get higher relevance.
func TestUpsertUpdatesSearchRankingForDescription(t *testing.T) {
	svc := NewService()

	// Insert agent with low-relevance description for "недвижимость"
	svc.UpsertAgent(makeEntry(
		"agent-generic",
		"Generic Agent",
		"Общая проверка документов клиента", // generic description, no "недвижимость"
		`{"skills":[{"id":"document_check","tags":["documents"]}]}`,
	))

	// Insert target agent with description that doesn't mention "недвижимость" yet
	svc.UpsertAgent(makeEntry(
		"agent-scoring",
		"Scoring Agent",
		"Кредитный скоринг клиента",
		`{"skills":[{"id":"scoring_skill","tags":["finance"]}]}`,
	))

	// Search for "недвижимость" - should find nothing or only generic results
	resp1, err := svc.Search(context.Background(), AgentSearchRequest{
		Text:     "недвижимость",
		MinScore: 0.001,
		Limit:    5,
	})
	require.NoError(t, err)
	// Either empty or doesn't contain agent-scoring
	for _, item := range resp1.Items {
		assert.NotEqual(t, "agent-scoring", item.AgentID, "agent-scoring should not appear before description update")
	}

	// Update agent-scoring to have strong relevance for "недвижимость"
	svc.UpsertAgent(makeEntry(
		"agent-scoring",
		"Property Valuation Agent",
		"Оценка недвижимости и ипотека", // now strongly relevant to "недвижимость"
		`{"skills":[{"id":"property_valuation","name":"Property Valuation","description":"Оценка недвижимости","tags":["property","real-estate"]}]}`,
	))

	// Search for "недвижимость" again - agent-scoring should now appear with high score
	resp2, err := svc.Search(context.Background(), AgentSearchRequest{
		Text:     "недвижимость",
		MinScore: 0.001,
		Limit:    5,
	})
	require.NoError(t, err)
	require.NotEmpty(t, resp2.Items, "Should find results after description update")

	// agent-scoring should be in top results (ideally first) with good score
	found := false
	for _, item := range resp2.Items {
		if item.AgentID == "agent-scoring" {
			found = true
			assert.Greater(t, item.Score, 0, "agent-scoring should have positive score after description update")
			// Verify it matches on the updated content
			assert.NotEmpty(t, item.MatchedTokens, "Should have matched tokens from updated description")
			break
		}
	}
	assert.True(t, found, "agent-scoring should appear in results after description update to include 'недвижимость'")
}
