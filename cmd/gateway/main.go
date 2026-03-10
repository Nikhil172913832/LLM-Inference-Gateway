package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/darklord/llm-inference-gateway/internal/backend"
	"github.com/darklord/llm-inference-gateway/internal/balancer"
	"github.com/darklord/llm-inference-gateway/internal/breaker"
	"github.com/darklord/llm-inference-gateway/internal/cache"
	"github.com/darklord/llm-inference-gateway/internal/config"
	"github.com/darklord/llm-inference-gateway/internal/gateway"
	"github.com/darklord/llm-inference-gateway/internal/metrics"
	"github.com/darklord/llm-inference-gateway/pkg/embeddings"
	pb "github.com/darklord/llm-inference-gateway/proto/gateway/v1"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	cfg, err := config.Load("config.yaml")
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	var addrs []string
	for _, b := range cfg.Backends {
		addrs = append(addrs, b.Addr)
	}

	// backend pool
	pool := backend.NewPool(addrs, logger)
	if err := pool.Connect(); err != nil {
		logger.Error("failed to connect backends", "error", err)
	}
	defer pool.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go pool.RunHealthChecks(ctx, 5_000_000_000)

	// load balancer
	lb := balancer.New(addrs, cfg.Balancer.EWMAAlpha)
	metrics.ActiveBackends.Set(float64(lb.HealthyCount()))

	// circuit breaker
	bm := breaker.NewManager(addrs, breaker.Config{
		FailureThreshold: cfg.Breaker.FailureThreshold,
		LatencyThreshold: cfg.Breaker.GetLatencyThreshold(),
		Timeout:          cfg.Breaker.GetTimeout(),
		HalfOpenRequests: cfg.Breaker.HalfOpenRequests,
	}, logger,
		func(addr string) {
			// on circuit open: mark backend unhealthy in balancer
			lb.MarkUnhealthy(addr)
			metrics.ActiveBackends.Set(float64(lb.HealthyCount()))
			logger.Warn("circuit opened, backend removed from pool", "addr", addr)
		},
		func(addr string) {
			// on circuit close: restore backend
			lb.MarkHealthy(addr)
			metrics.ActiveBackends.Set(float64(lb.HealthyCount()))
			logger.Info("circuit closed, backend restored", "addr", addr)
		},
	)

	// semantic cache
	var sc *cache.SemanticCache
	if cfg.Cache.Enabled {
		embedder := embeddings.NewHashEmbedder(cfg.Cache.EmbeddingDim)
		sc = cache.New(embedder, cfg.Cache.SimilarityThreshold, cfg.Cache.MaxEntries, cfg.Cache.GetTTL(), logger)
		go sc.StartEviction(ctx, cfg.Cache.GetTTL()/10)
		logger.Info("semantic cache enabled",
			"max_entries", cfg.Cache.MaxEntries,
			"threshold", cfg.Cache.SimilarityThreshold,
		)
	}

	srv := gateway.NewServer(lb, pool, sc, bm, logger)

	grpcServer := grpc.NewServer()
	pb.RegisterInferenceServiceServer(grpcServer, srv)

	// metrics server
	go func() {
		mux := http.NewServeMux()
		mux.Handle("/metrics", promhttp.Handler())
		metricsAddr := fmt.Sprintf(":%d", cfg.Server.MetricsPort)
		logger.Info("metrics server starting", "addr", metricsAddr)
		if err := http.ListenAndServe(metricsAddr, mux); err != nil {
			logger.Error("metrics server failed", "error", err)
		}
	}()

	// grpc server
	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Server.GRPCPort))
	if err != nil {
		logger.Error("failed to listen", "error", err)
		os.Exit(1)
	}

	go func() {
		logger.Info("gateway starting", "port", cfg.Server.GRPCPort)
		if err := grpcServer.Serve(lis); err != nil {
			logger.Error("grpc server failed", "error", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("shutting down...")
	cancel()
	grpcServer.GracefulStop()
	logger.Info("server stopped")
}
