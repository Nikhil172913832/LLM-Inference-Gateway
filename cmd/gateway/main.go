package main

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/darklord/llm-inference-gateway/internal/config"
	"github.com/darklord/llm-inference-gateway/internal/gateway"
	pb "github.com/darklord/llm-inference-gateway/proto/gateway/v1"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
)

// stubBalancer is a placeholder until we build the real one
type stubBalancer struct {
	addrs []string
	idx   int
}

func (b *stubBalancer) Pick() (string, error) {
	if len(b.addrs) == 0 {
		return "", fmt.Errorf("no backends configured")
	}
	addr := b.addrs[b.idx%len(b.addrs)]
	b.idx++
	return addr, nil
}

func (b *stubBalancer) Record(addr string, latency time.Duration) {}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	cfg, err := config.Load("config.yaml")
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	// collect backend addresses
	var addrs []string
	for _, b := range cfg.Backends {
		addrs = append(addrs, b.Addr)
	}

	balancer := &stubBalancer{addrs: addrs}
	srv := gateway.NewServer(balancer, logger)

	grpcServer := grpc.NewServer()
	pb.RegisterInferenceServiceServer(grpcServer, srv)

	// start metrics server
	go func() {
		mux := http.NewServeMux()
		mux.Handle("/metrics", promhttp.Handler())
		metricsAddr := fmt.Sprintf(":%d", cfg.Server.MetricsPort)
		logger.Info("metrics server starting", "addr", metricsAddr)
		if err := http.ListenAndServe(metricsAddr, mux); err != nil {
			logger.Error("metrics server failed", "error", err)
		}
	}()

	// start grpc server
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

	// graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("shutting down...")
	grpcServer.GracefulStop()
	logger.Info("server stopped")
}
