package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	RequestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "gateway_request_duration_seconds",
		Help:    "Time spent processing inference requests",
		Buckets: []float64{0.01, 0.025, 0.05, 0.1, 0.18, 0.25, 0.5, 1.0, 2.5},
	}, []string{"backend", "status"})

	CacheHits = promauto.NewCounter(prometheus.CounterOpts{
		Name: "gateway_cache_hits_total",
		Help: "Number of cache hits",
	})

	CacheMisses = promauto.NewCounter(prometheus.CounterOpts{
		Name: "gateway_cache_misses_total",
		Help: "Number of cache misses",
	})

	CircuitState = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "gateway_circuit_state",
		Help: "Circuit breaker state per backend (0=closed, 1=half-open, 2=open)",
	}, []string{"backend"})

	TokensProcessed = promauto.NewCounter(prometheus.CounterOpts{
		Name: "gateway_tokens_processed_total",
		Help: "Total tokens generated",
	})

	RequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "gateway_requests_total",
		Help: "Total number of inference requests",
	}, []string{"status"})

	ActiveBackends = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "gateway_active_backends",
		Help: "Number of healthy backends",
	})
)
