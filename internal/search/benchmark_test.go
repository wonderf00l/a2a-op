package search

import (
	"context"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func BenchmarkSearch500Agents(b *testing.B) {
	svc := NewService()
	for i := 0; i < 500; i++ {
		svc.UpsertAgent(makeEntry(
			fmt.Sprintf("agent-%03d", i),
			fmt.Sprintf("Agent %03d", i),
			"Кредитный скоринг заемщика и проверка дохода клиента",
			fmt.Sprintf(`{"skills":[{"id":"credit_scoring_%03d","description":"Оценка кредитоспособности клиента","tags":["credit","risk"]}]}`, i),
		))
	}
	req := AgentSearchRequest{Text: "кредитный скоринг клиента", Limit: 3}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := svc.Search(context.Background(), req)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSearch500AgentsFuzzyFallback(b *testing.B) {
	svc := NewService()
	for i := 0; i < 500; i++ {
		svc.UpsertAgent(makeEntry(
			fmt.Sprintf("agent-%03d", i),
			fmt.Sprintf("Agent %03d", i),
			"Кредитный скоринг заемщика и проверка дохода клиента",
			fmt.Sprintf(`{"skills":[{"id":"credit_scoring_%03d","description":"Оценка кредитоспособности клиента","tags":["credit","risk"]}]}`, i),
		))
	}
	req := AgentSearchRequest{Text: "zzzzzz qqqqqq", Limit: 3}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := svc.Search(context.Background(), req)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func TestSearch500AgentsLatencyGate(t *testing.T) {
	svc := NewService()
	for i := 0; i < 500; i++ {
		svc.UpsertAgent(makeEntry(
			fmt.Sprintf("agent-%03d", i),
			fmt.Sprintf("Agent %03d", i),
			"Кредитный скоринг заемщика и проверка дохода клиента",
			fmt.Sprintf(`{"skills":[{"id":"credit_scoring_%03d","description":"Оценка кредитоспособности клиента","tags":["credit","risk"]}]}`, i),
		))
	}

	req := AgentSearchRequest{Text: "кредитный скоринг клиента", Limit: 3}
	durations := make([]time.Duration, 0, 200)
	for i := 0; i < 200; i++ {
		start := time.Now()
		_, err := svc.Search(context.Background(), req)
		require.NoError(t, err)
		durations = append(durations, time.Since(start))
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p99 := durations[int(float64(len(durations))*0.99)-1]
	require.Less(t, p99, 5*time.Millisecond, "search p99 for 500 agents must stay below rollout gate")
}

func TestSearch500AgentsFuzzyLatencyGate(t *testing.T) {
	svc := NewService()
	for i := 0; i < 500; i++ {
		svc.UpsertAgent(makeEntry(
			fmt.Sprintf("agent-%03d", i),
			fmt.Sprintf("Agent %03d", i),
			"Кредитный скоринг заемщика и проверка дохода клиента",
			fmt.Sprintf(`{"skills":[{"id":"credit_scoring_%03d","description":"Оценка кредитоспособности клиента","tags":["credit","risk"]}]}`, i),
		))
	}

	req := AgentSearchRequest{Text: "zzzzzz qqqqqq", Limit: 3}
	durations := make([]time.Duration, 0, 200)
	for i := 0; i < 200; i++ {
		start := time.Now()
		_, err := svc.Search(context.Background(), req)
		require.NoError(t, err)
		durations = append(durations, time.Since(start))
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p99 := durations[int(float64(len(durations))*0.99)-1]
	require.Less(t, p99, 5*time.Millisecond, "fuzzy fallback p99 for 500 agents must stay below rollout gate")
}
