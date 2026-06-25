package search

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

var (
	searchLatency = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name:    "search_latency_seconds",
		Help:    "Agent search latency in seconds.",
		Buckets: prometheus.DefBuckets,
	})
	searchZeroResult = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "search_zero_result_total",
		Help: "Total number of searches returning zero results.",
	})
	searchLowConfidence = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "search_low_confidence_total",
		Help: "Total number of searches whose top result has low confidence.",
	})
	searchFuzzyFallback = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "search_fuzzy_fallback_total",
		Help: "Total number of searches using fuzzy fallback.",
	})
	searchConfigShortTokenCount = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "search_config_short_token_count",
		Help: "Configured short token whitelist size.",
	})
)

func init() {
	metrics.Registry.MustRegister(searchLatency, searchZeroResult, searchLowConfidence, searchFuzzyFallback, searchConfigShortTokenCount)
}

func observeSearch(start time.Time, items []AgentSearchItem, fuzzyUsed bool, shortTokenCount int) {
	searchLatency.Observe(time.Since(start).Seconds())
	searchConfigShortTokenCount.Set(float64(shortTokenCount))
	if len(items) == 0 {
		searchZeroResult.Inc()
	}
	if len(items) > 0 && items[0].Confidence == "low" {
		searchLowConfidence.Inc()
	}
	if fuzzyUsed {
		searchFuzzyFallback.Inc()
	}
}
