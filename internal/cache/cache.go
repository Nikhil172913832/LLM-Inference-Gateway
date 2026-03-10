package cache

import (
	"context"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/darklord/llm-inference-gateway/internal/metrics"
	"github.com/darklord/llm-inference-gateway/pkg/embeddings"
	pb "github.com/darklord/llm-inference-gateway/proto/gateway/v1"
)

type entry struct {
	embedding []float32
	response  *pb.InferResponse
	createdAt time.Time
	lastUsed  time.Time
}

type SemanticCache struct {
	mu        sync.RWMutex
	entries   []*entry
	embedder  embeddings.Client
	threshold float64 // cosine similarity threshold
	maxSize   int
	ttl       time.Duration
	logger    *slog.Logger
}

func New(embedder embeddings.Client, threshold float64, maxSize int, ttl time.Duration, logger *slog.Logger) *SemanticCache {
	return &SemanticCache{
		entries:   make([]*entry, 0),
		embedder:  embedder,
		threshold: threshold,
		maxSize:   maxSize,
		ttl:       ttl,
		logger:    logger,
	}
}

// Lookup searches for a semantically similar prompt in the cache.
// Returns the cached response and true if found, nil and false otherwise.
func (c *SemanticCache) Lookup(ctx context.Context, prompt string) (*pb.InferResponse, bool) {
	vec, err := c.embedder.Embed(ctx, prompt)
	if err != nil {
		c.logger.Warn("embedding failed, skipping cache", "error", err)
		metrics.CacheMisses.Inc()
		return nil, false
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	var bestSim float64
	var bestEntry *entry

	now := time.Now()
	for _, e := range c.entries {
		// skip expired entries
		if now.Sub(e.createdAt) > c.ttl {
			continue
		}

		sim := cosineSimilarity(vec, e.embedding)
		if sim > bestSim {
			bestSim = sim
			bestEntry = e
		}
	}

	if bestEntry != nil && bestSim >= c.threshold {
		bestEntry.lastUsed = now
		metrics.CacheHits.Inc()
		c.logger.Debug("cache hit", "similarity", bestSim)

		resp := *bestEntry.response
		resp.FromCache = true
		return &resp, true
	}

	metrics.CacheMisses.Inc()
	return nil, false
}

// Store adds a prompt-response pair to the cache asynchronously.
func (c *SemanticCache) Store(prompt string, response *pb.InferResponse) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		vec, err := c.embedder.Embed(ctx, prompt)
		if err != nil {
			c.logger.Warn("failed to embed for caching", "error", err)
			return
		}

		c.mu.Lock()
		defer c.mu.Unlock()

		// evict if at capacity (LRU)
		if len(c.entries) >= c.maxSize {
			c.evictOldest()
		}

		c.entries = append(c.entries, &entry{
			embedding: vec,
			response:  response,
			createdAt: time.Now(),
			lastUsed:  time.Now(),
		})

		c.logger.Debug("cached response", "total_entries", len(c.entries))
	}()
}

// StartEviction runs periodic cleanup of expired entries.
func (c *SemanticCache) StartEviction(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.cleanup()
		}
	}
}

func (c *SemanticCache) cleanup() {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	alive := make([]*entry, 0, len(c.entries))
	evicted := 0

	for _, e := range c.entries {
		if now.Sub(e.createdAt) < c.ttl {
			alive = append(alive, e)
		} else {
			evicted++
		}
	}

	if evicted > 0 {
		c.entries = alive
		c.logger.Info("evicted expired entries", "count", evicted, "remaining", len(c.entries))
	}
}

func (c *SemanticCache) evictOldest() {
	if len(c.entries) == 0 {
		return
	}

	oldest := 0
	for i, e := range c.entries {
		if e.lastUsed.Before(c.entries[oldest].lastUsed) {
			oldest = i
		}
	}

	// swap with last and truncate
	c.entries[oldest] = c.entries[len(c.entries)-1]
	c.entries = c.entries[:len(c.entries)-1]
}

// Size returns current number of entries.
func (c *SemanticCache) Size() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.entries)
}

func cosineSimilarity(a, b []float32) float64 {
	if len(a) != len(b) {
		return 0
	}

	var dot, normA, normB float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		normA += float64(a[i]) * float64(a[i])
		normB += float64(b[i]) * float64(b[i])
	}

	denom := math.Sqrt(normA) * math.Sqrt(normB)
	if denom == 0 {
		return 0
	}
	return dot / denom
}
