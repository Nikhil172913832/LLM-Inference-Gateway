package main

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand"
	"net"
	"os"
	"strconv"
	"time"

	pb "github.com/darklord/llm-inference-gateway/proto/gateway/v1"
	"google.golang.org/grpc"
)

type mockServer struct {
	pb.UnimplementedInferenceServiceServer
	baseLatency time.Duration
	logger      *slog.Logger
}

func (s *mockServer) Infer(ctx context.Context, req *pb.InferRequest) (*pb.InferResponse, error) {
	// simulate some jitter around base latency
	jitter := time.Duration(rand.Intn(50)) * time.Millisecond
	delay := s.baseLatency + jitter
	time.Sleep(delay)

	tokens := int32(len(req.Prompt)/4) + req.MaxTokens/2
	if tokens < 10 {
		tokens = 10
	}

	resp := &pb.InferResponse{
		Text:       fmt.Sprintf("Mock response to: %s", req.Prompt[:min(len(req.Prompt), 50)]),
		TokensUsed: tokens,
		LatencyMs:  float32(delay.Milliseconds()),
		FromCache:  false,
		Model:      req.Model,
	}

	s.logger.Info("served request", "tokens", tokens, "latency_ms", delay.Milliseconds())
	return resp, nil
}

func (s *mockServer) InferStream(req *pb.InferRequest, stream pb.InferenceService_InferStreamServer) error {
	tokens := int(req.MaxTokens)
	if tokens == 0 {
		tokens = 20
	}

	words := []string{"The", "quick", "brown", "fox", "jumps", "over", "the", "lazy", "dog", "and", "then", "runs", "away", "into", "the", "forest"}

	for i := 0; i < tokens; i++ {
		jitter := time.Duration(rand.Intn(10)) * time.Millisecond
		time.Sleep(s.baseLatency/time.Duration(tokens) + jitter)

		word := words[rand.Intn(len(words))]
		done := i == tokens-1

		if err := stream.Send(&pb.InferStreamResponse{
			Token:      word + " ",
			Done:       done,
			TokensUsed: int32(i + 1),
			LatencyMs:  float32(time.Duration(i) * s.baseLatency / time.Duration(tokens) / time.Millisecond),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *mockServer) HealthCheck(ctx context.Context, req *pb.HealthCheckRequest) (*pb.HealthCheckResponse, error) {
	return &pb.HealthCheckResponse{
		Status:        "serving",
		UptimeSeconds: 0,
	}, nil
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	port := 50052
	if p := os.Getenv("PORT"); p != "" {
		if v, err := strconv.Atoi(p); err == nil {
			port = v
		}
	}

	latencyMs := 100
	if l := os.Getenv("LATENCY_MS"); l != "" {
		if v, err := strconv.Atoi(l); err == nil {
			latencyMs = v
		}
	}

	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		logger.Error("failed to listen", "error", err)
		os.Exit(1)
	}

	s := grpc.NewServer()
	mock := &mockServer{
		baseLatency: time.Duration(latencyMs) * time.Millisecond,
		logger:      logger,
	}
	pb.RegisterInferenceServiceServer(s, mock)

	logger.Info("mock backend starting", "port", port, "latency_ms", latencyMs)
	if err := s.Serve(lis); err != nil {
		logger.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
