package search

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

type goldQueriesFile struct {
	Queries []goldQuery `yaml:"queries"`
}

type goldQuery struct {
	ID                 string   `yaml:"id"`
	Text               string   `yaml:"text"`
	Skills             []string `yaml:"skills"`
	Tags               []string `yaml:"tags"`
	MinScore           float64  `yaml:"minScore"`
	ExpectedAgent      string   `yaml:"expectedAgent"`
	ExpectedAgents     []string `yaml:"expectedAgents"`
	ExpectedCapability string   `yaml:"expectedCapability"`
	ExpectedConfidence string   `yaml:"expectedConfidence"`
}

func TestSearchGoldSetCore(t *testing.T) {
	svc := NewService()
	loadGoldSetFixtures(t, svc)

	data, err := os.ReadFile("testdata/gold_queries.yaml")
	require.NoError(t, err)
	var file goldQueriesFile
	require.NoError(t, yaml.Unmarshal(data, &file))
	require.GreaterOrEqual(t, len(file.Queries), 10)

	for _, tc := range file.Queries {
		t.Run(tc.ID, func(t *testing.T) {
			resp, err := svc.Search(context.Background(), AgentSearchRequest{
				Text:     tc.Text,
				Skills:   tc.Skills,
				Tags:     tc.Tags,
				MinScore: tc.MinScore,
				Limit:    5,
			})
			require.NoError(t, err)
			require.NotEmpty(t, resp.Items)
			if tc.ExpectedAgent != "" {
				require.Equal(t, tc.ExpectedAgent, resp.Items[0].AgentID)
			}
			if tc.ExpectedCapability != "" {
				require.NotNil(t, resp.Items[0].Capability)
				require.Equal(t, tc.ExpectedCapability, resp.Items[0].Capability.ID)
			}
			if tc.ExpectedConfidence != "" {
				require.Equal(t, tc.ExpectedConfidence, resp.Items[0].Confidence)
			}
			for _, expectedAgent := range tc.ExpectedAgents {
				require.True(t, containsAgent(resp.Items, expectedAgent), "missing expected agent %s in %#v", expectedAgent, resp.Items)
			}
		})
	}
}

func loadGoldSetFixtures(t *testing.T, svc *Service) {
	t.Helper()
	svc.UpsertAgent(makeEntry("agent-scoring", "Credit Scoring Agent", "Кредитный скоринг заемщика, расчёт PD и LTV", `{"skills":[{"id":"credit_scoring","name":"Credit scoring","description":"Оценка кредитоспособности клиента","tags":["credit","risk"],"searchTerms":["скоринг","кредитный скоринг"],"priority":100},{"id":"pd_ltv_check","name":"PD LTV check","description":"Расчёт probability of default и loan-to-value","tags":["pd","ltv","risk"],"abbreviations":["pd","ltv"],"priority":80}]}`))
	svc.UpsertAgent(makeEntry("agent-income-verification", "Income Verification Agent", "Проверка дохода клиента через НДФЛ", `{"skills":[{"id":"income_verification","name":"Income verification","description":"Проверка дохода по справкам 2НДФЛ","tags":["income","documents","ndfl","2ndfl"],"searchTerms":["проверка дохода","salary verification"],"abbreviations":["ndfl","2ndfl"]}]}`))
	svc.UpsertAgent(makeEntry("agent-compliance", "Compliance Agent", "KYC AML проверка клиента", `{"skills":[{"id":"kyc_aml_check","name":"KYC AML check","description":"Know Your Customer и Anti Money Laundering проверка","tags":["kyc","aml","compliance"],"abbreviations":["kyc","aml"]}]}`))
	svc.UpsertAgent(makeEntry("agent-property-valuation", "Property Valuation Agent", "Оценка недвижимости для ипотечных заявок", `{"skills":[{"id":"property_valuation","name":"Property valuation","description":"Оценка рыночной стоимости недвижимости","tags":["property","valuation","mortgage"],"searchTerms":["оценка недвижимости","real estate valuation"],"priority":100}]}`))
	svc.UpsertAgent(makeEntry("agent-document", "Document Agent", "Обработка документов клиента", `{"skills":[{"id":"document_check","name":"Document check","description":"Проверка общих документов клиента","tags":["documents"]}]}`))
}

func containsAgent(items []AgentSearchItem, agentID string) bool {
	for _, item := range items {
		if item.AgentID == agentID {
			return true
		}
	}
	return false
}
