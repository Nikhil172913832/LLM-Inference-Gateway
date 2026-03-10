package balancer

import (
	"fmt"
	"sync"
	"time"
)

// Balancer picks the backend with the lowest estimated latency
// using exponentially weighted moving average (EWMA).
type Balancer struct {
	mu       sync.RWMutex
	backends map[string]*backendStats
	alpha    float64 // EWMA smoothing factor (higher = more reactive)
}

type backendStats struct {
	addr    string
	ewma    float64 // in milliseconds
	healthy bool
}

func New(addrs []string, alpha float64) *Balancer {
	if alpha <= 0 || alpha > 1 {
		alpha = 0.3
	}

	backends := make(map[string]*backendStats, len(addrs))
	for _, addr := range addrs {
		backends[addr] = &backendStats{
			addr:    addr,
			ewma:    0,
			healthy: true,
		}
	}

	return &Balancer{
		backends: backends,
		alpha:    alpha,
	}
}

// Pick returns the healthy backend with the lowest EWMA latency.
func (b *Balancer) Pick() (string, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	var best *backendStats
	for _, bs := range b.backends {
		if !bs.healthy {
			continue
		}
		if best == nil || bs.ewma < best.ewma {
			best = bs
		}
	}

	if best == nil {
		return "", fmt.Errorf("no healthy backends available")
	}
	return best.addr, nil
}

// Record updates the EWMA for a backend after a completed request.
func (b *Balancer) Record(addr string, latency time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()

	bs, ok := b.backends[addr]
	if !ok {
		return
	}

	ms := float64(latency.Milliseconds())
	if bs.ewma == 0 {
		bs.ewma = ms
	} else {
		bs.ewma = b.alpha*ms + (1-b.alpha)*bs.ewma
	}
}

// MarkUnhealthy takes a backend out of the pick pool.
func (b *Balancer) MarkUnhealthy(addr string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if bs, ok := b.backends[addr]; ok {
		bs.healthy = false
	}
}

// MarkHealthy puts a backend back in the pick pool.
func (b *Balancer) MarkHealthy(addr string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if bs, ok := b.backends[addr]; ok {
		bs.healthy = true
	}
}

// HealthyCount returns the number of healthy backends.
func (b *Balancer) HealthyCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	count := 0
	for _, bs := range b.backends {
		if bs.healthy {
			count++
		}
	}
	return count
}

// GetEWMA returns the current EWMA for a backend (for testing/metrics).
func (b *Balancer) GetEWMA(addr string) float64 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if bs, ok := b.backends[addr]; ok {
		return bs.ewma
	}
	return 0
}
