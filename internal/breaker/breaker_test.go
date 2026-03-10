package breaker

import (
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestBreakerTripsOnFailures(t *testing.T) {
	var opened bool
	cfg := Config{
		FailureThreshold: 5,
		Timeout:          time.Second,
		HalfOpenRequests: 1,
	}

	m := NewManager([]string{"test:50051"}, cfg, testLogger(),
		func(addr string) { opened = true },
		func(addr string) {},
	)

	// generate enough failures to trip the breaker
	for i := 0; i < 10; i++ {
		m.Execute("test:50051", func() (any, error) {
			return nil, errors.New("backend down")
		})
	}

	if !opened {
		t.Error("circuit breaker should have opened after repeated failures")
	}
}

func TestBreakerAllowsSuccessfulCalls(t *testing.T) {
	cfg := Config{
		FailureThreshold: 5,
		Timeout:          time.Second,
		HalfOpenRequests: 1,
	}

	m := NewManager([]string{"test:50051"}, cfg, testLogger(), nil, nil)

	result, err := m.Execute("test:50051", func() (any, error) {
		return "ok", nil
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "ok" {
		t.Errorf("expected 'ok', got %v", result)
	}
}

func TestBreakerRecovery(t *testing.T) {
	var closed bool
	cfg := Config{
		FailureThreshold: 3,
		Timeout:          500 * time.Millisecond,
		HalfOpenRequests: 1,
	}

	m := NewManager([]string{"test:50051"}, cfg, testLogger(),
		func(addr string) {},
		func(addr string) { closed = true },
	)

	// trip the breaker
	for i := 0; i < 10; i++ {
		m.Execute("test:50051", func() (any, error) {
			return nil, errors.New("fail")
		})
	}

	// wait for timeout to allow half-open
	time.Sleep(600 * time.Millisecond)

	// successful call should close the breaker
	m.Execute("test:50051", func() (any, error) {
		return "recovered", nil
	})

	if !closed {
		t.Error("circuit breaker should have closed after recovery")
	}
}
