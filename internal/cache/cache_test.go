package cache

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/darklord/llm-inference-gateway/pkg/embeddings"
	pb "github.com/darklord/llm-inference-gateway/proto/gateway/v1"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestCacheHitOnIdenticalPrompt(t *testing.T) {
	embedder := embeddings.NewHashEmbedder(64)
	c := New(embedder, 0.9, 100, time.Hour, testLogger())

	resp := &pb.InferResponse{Text: "hello world", TokensUsed: 10}
	prompt := "what is the meaning of life"

	// store and wait a bit for async write
	c.Store(prompt, resp)
	time.Sleep(100 * time.Millisecond)

	got, hit := c.Lookup(context.Background(), prompt)
	if !hit {
		t.Fatal("expected cache hit on identical prompt")
	}
	if got.Text != "hello world" {
		t.Errorf("expected 'hello world', got '%s'", got.Text)
	}
	if !got.FromCache {
		t.Error("FromCache should be true")
	}
}

func TestCacheMissOnDifferentPrompt(t *testing.T) {
	embedder := embeddings.NewHashEmbedder(64)
	c := New(embedder, 0.99, 100, time.Hour, testLogger())

	resp := &pb.InferResponse{Text: "answer", TokensUsed: 5}
	c.Store("tell me about golang", resp)
	time.Sleep(100 * time.Millisecond)

	_, hit := c.Lookup(context.Background(), "what's the weather like tomorrow")
	if hit {
		t.Error("expected cache miss on very different prompt")
	}
}

func TestCacheTTLExpiry(t *testing.T) {
	embedder := embeddings.NewHashEmbedder(64)
	c := New(embedder, 0.9, 100, 50*time.Millisecond, testLogger())

	c.Store("test prompt", &pb.InferResponse{Text: "resp"})
	time.Sleep(100 * time.Millisecond)

	// entry should be stored
	if c.Size() != 1 {
		t.Fatalf("expected 1 entry, got %d", c.Size())
	}

	// but lookup should miss because TTL expired
	_, hit := c.Lookup(context.Background(), "test prompt")
	if hit {
		t.Error("expected cache miss after TTL expiry")
	}
}

func TestCacheEvictsOnCapacity(t *testing.T) {
	embedder := embeddings.NewHashEmbedder(64)
	c := New(embedder, 0.9, 3, time.Hour, testLogger())

	for i := 0; i < 5; i++ {
		c.Store("prompt"+string(rune('A'+i)), &pb.InferResponse{Text: "resp"})
		time.Sleep(50 * time.Millisecond)
	}

	if c.Size() > 3 {
		t.Errorf("cache should not exceed max size, got %d", c.Size())
	}
}

func TestCosineSimilarity(t *testing.T) {
	a := []float32{1, 0, 0}
	b := []float32{1, 0, 0}

	sim := cosineSimilarity(a, b)
	if sim < 0.99 {
		t.Errorf("identical vectors should have similarity ~1.0, got %f", sim)
	}

	c := []float32{0, 1, 0}
	sim = cosineSimilarity(a, c)
	if sim > 0.01 {
		t.Errorf("orthogonal vectors should have similarity ~0.0, got %f", sim)
	}
}
