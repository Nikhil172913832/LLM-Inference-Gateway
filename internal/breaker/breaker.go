package breaker

import (
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/darklord/llm-inference-gateway/internal/metrics"
	"github.com/sony/gobreaker/v2"
)

type Manager struct {
	mu       sync.RWMutex
	breakers map[string]*gobreaker.CircuitBreaker[any]
	logger   *slog.Logger
	onOpen   func(addr string)
	onClose  func(addr string)
}

type Config struct {
	FailureThreshold int
	LatencyThreshold time.Duration
	Timeout          time.Duration
	HalfOpenRequests int
}

func NewManager(addrs []string, cfg Config, logger *slog.Logger, onOpen, onClose func(string)) *Manager {
	m := &Manager{
		breakers: make(map[string]*gobreaker.CircuitBreaker[any], len(addrs)),
		logger:   logger,
		onOpen:   onOpen,
		onClose:  onClose,
	}

	for _, addr := range addrs {
		m.breakers[addr] = m.newBreaker(addr, cfg)
	}

	return m
}

func (m *Manager) newBreaker(addr string, cfg Config) *gobreaker.CircuitBreaker[any] {
	maxRequests := uint32(cfg.HalfOpenRequests)
	if maxRequests == 0 {
		maxRequests = 3
	}

	failureThreshold := uint32(cfg.FailureThreshold)
	if failureThreshold == 0 {
		failureThreshold = 5
	}

	settings := gobreaker.Settings{
		Name:        fmt.Sprintf("backend-%s", addr),
		MaxRequests: maxRequests,
		Interval:    10 * time.Second,
		Timeout:     cfg.Timeout,

		ReadyToTrip: func(counts gobreaker.Counts) bool {
			failureRatio := float64(counts.TotalFailures) / float64(counts.Requests)
			return counts.Requests >= failureThreshold && failureRatio >= 0.5
		},

		OnStateChange: func(name string, from gobreaker.State, to gobreaker.State) {
			m.logger.Warn("circuit breaker state change",
				"backend", addr,
				"from", from.String(),
				"to", to.String(),
			)

			switch to {
			case gobreaker.StateOpen:
				metrics.CircuitState.WithLabelValues(addr).Set(2)
				if m.onOpen != nil {
					m.onOpen(addr)
				}
			case gobreaker.StateHalfOpen:
				metrics.CircuitState.WithLabelValues(addr).Set(1)
			case gobreaker.StateClosed:
				metrics.CircuitState.WithLabelValues(addr).Set(0)
				if m.onClose != nil {
					m.onClose(addr)
				}
			}
		},
	}

	return gobreaker.NewCircuitBreaker[any](settings)
}

// Execute wraps a function call through the circuit breaker for a given backend.
func (m *Manager) Execute(addr string, fn func() (any, error)) (any, error) {
	m.mu.RLock()
	cb, ok := m.breakers[addr]
	m.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("no breaker for backend: %s", addr)
	}

	return cb.Execute(fn)
}

// State returns the current state of a backend's circuit breaker.
func (m *Manager) State(addr string) gobreaker.State {
	m.mu.RLock()
	cb, ok := m.breakers[addr]
	m.mu.RUnlock()

	if !ok {
		return gobreaker.StateClosed
	}
	return cb.State()
}
