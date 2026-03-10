package balancer

import (
	"testing"
	"time"
)

func TestPickLowestLatency(t *testing.T) {
	b := New([]string{"a:50051", "b:50052", "c:50053"}, 0.5)

	// simulate some requests with different latencies
	b.Record("a:50051", 100*time.Millisecond)
	b.Record("b:50052", 50*time.Millisecond)
	b.Record("c:50053", 200*time.Millisecond)

	addr, err := b.Pick()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if addr != "b:50052" {
		t.Errorf("expected b:50052, got %s", addr)
	}
}

func TestPickSkipsUnhealthy(t *testing.T) {
	b := New([]string{"a:50051", "b:50052"}, 0.5)

	b.Record("a:50051", 50*time.Millisecond)
	b.Record("b:50052", 100*time.Millisecond)

	// a is faster but mark it unhealthy
	b.MarkUnhealthy("a:50051")

	addr, err := b.Pick()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if addr != "b:50052" {
		t.Errorf("expected b:50052, got %s", addr)
	}
}

func TestPickNoHealthyBackends(t *testing.T) {
	b := New([]string{"a:50051"}, 0.5)
	b.MarkUnhealthy("a:50051")

	_, err := b.Pick()
	if err == nil {
		t.Error("expected error when no healthy backends")
	}
}

func TestEWMAConverges(t *testing.T) {
	b := New([]string{"a:50051"}, 0.3)

	// record consistently low latency
	for i := 0; i < 20; i++ {
		b.Record("a:50051", 50*time.Millisecond)
	}

	ewma := b.GetEWMA("a:50051")
	if ewma < 49 || ewma > 51 {
		t.Errorf("EWMA should converge near 50ms, got %.2f", ewma)
	}
}

func TestMarkHealthyRestoresBackend(t *testing.T) {
	b := New([]string{"a:50051"}, 0.5)
	b.Record("a:50051", 50*time.Millisecond)

	b.MarkUnhealthy("a:50051")
	_, err := b.Pick()
	if err == nil {
		t.Error("should fail with unhealthy backend")
	}

	b.MarkHealthy("a:50051")
	addr, err := b.Pick()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if addr != "a:50051" {
		t.Errorf("expected a:50051, got %s", addr)
	}
}
