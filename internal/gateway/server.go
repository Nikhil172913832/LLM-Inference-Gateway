package gateway

import (
	"context"
	"log/slog"
	"time"

	"github.com/darklord/llm-inference-gateway/internal/backend"
	"github.com/darklord/llm-inference-gateway/internal/breaker"
	"github.com/darklord/llm-inference-gateway/internal/cache"
	"github.com/darklord/llm-inference-gateway/internal/metrics"
	pb "github.com/darklord/llm-inference-gateway/proto/gateway/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type BackendPicker interface {
	Pick() (string, error)
	Record(addr string, latency time.Duration)
}

type Server struct {
	pb.UnimplementedInferenceServiceServer
	balancer  BackendPicker
	pool      *backend.Pool
	cache     *cache.SemanticCache
	breakers  *breaker.Manager
	startTime time.Time
	logger    *slog.Logger
}

func NewServer(balancer BackendPicker, pool *backend.Pool, sc *cache.SemanticCache, bm *breaker.Manager, logger *slog.Logger) *Server {
	return &Server{
		balancer:  balancer,
		pool:      pool,
		cache:     sc,
		breakers:  bm,
		startTime: time.Now(),
		logger:    logger,
	}
}

func (s *Server) Infer(ctx context.Context, req *pb.InferRequest) (*pb.InferResponse, error) {
	if req.Prompt == "" {
		return nil, status.Error(codes.InvalidArgument, "prompt cannot be empty")
	}

	start := time.Now()

	// check cache first
	if s.cache != nil {
		if resp, hit := s.cache.Lookup(ctx, req.Prompt); hit {
			resp.LatencyMs = float32(time.Since(start).Milliseconds())
			metrics.RequestsTotal.WithLabelValues("ok").Inc()
			s.logger.Info("served from cache",
				"latency_ms", time.Since(start).Milliseconds(),
			)
			return resp, nil
		}
	}

	addr, err := s.balancer.Pick()
	if err != nil {
		s.logger.Error("no backends available", "error", err)
		metrics.RequestsTotal.WithLabelValues("unavailable").Inc()
		return nil, status.Error(codes.Unavailable, "no healthy backends")
	}

	client, err := s.pool.GetClient(addr)
	if err != nil {
		s.logger.Error("failed to get client", "addr", addr, "error", err)
		metrics.RequestsTotal.WithLabelValues("error").Inc()
		return nil, status.Error(codes.Internal, "backend connection failed")
	}

	// forward through circuit breaker
	var resp *pb.InferResponse
	if s.breakers != nil {
		result, cbErr := s.breakers.Execute(addr, func() (any, error) {
			return client.Infer(ctx, req)
		})
		if cbErr != nil {
			s.logger.Error("request failed (circuit breaker)", "addr", addr, "error", cbErr)
			metrics.RequestsTotal.WithLabelValues("error").Inc()
			metrics.RequestDuration.WithLabelValues(addr, "error").Observe(time.Since(start).Seconds())
			return nil, status.Error(codes.Internal, "inference failed")
		}
		resp = result.(*pb.InferResponse)
	} else {
		resp, err = client.Infer(ctx, req)
		if err != nil {
			s.logger.Error("backend inference failed", "addr", addr, "error", err)
			metrics.RequestsTotal.WithLabelValues("error").Inc()
			return nil, status.Error(codes.Internal, "inference failed")
		}
	}

	latency := time.Since(start)
	s.balancer.Record(addr, latency)

	// cache the response (async)
	if s.cache != nil {
		s.cache.Store(req.Prompt, resp)
	}

	metrics.RequestDuration.WithLabelValues(addr, "ok").Observe(latency.Seconds())
	metrics.RequestsTotal.WithLabelValues("ok").Inc()
	metrics.TokensProcessed.Add(float64(resp.TokensUsed))

	resp.LatencyMs = float32(latency.Milliseconds())
	s.logger.Info("request served",
		"backend", addr,
		"latency_ms", latency.Milliseconds(),
		"tokens", resp.TokensUsed,
	)

	return resp, nil
}

func (s *Server) InferStream(req *pb.InferRequest, stream pb.InferenceService_InferStreamServer) error {
	if req.Prompt == "" {
		return status.Error(codes.InvalidArgument, "prompt cannot be empty")
	}

	addr, err := s.balancer.Pick()
	if err != nil {
		return status.Error(codes.Unavailable, "no healthy backends")
	}

	client, err := s.pool.GetClient(addr)
	if err != nil {
		return status.Error(codes.Internal, "backend connection failed")
	}

	start := time.Now()
	backendStream, err := client.InferStream(stream.Context(), req)
	if err != nil {
		return status.Error(codes.Internal, "backend stream failed")
	}

	for {
		resp, err := backendStream.Recv()
		if err != nil {
			break
		}
		if err := stream.Send(resp); err != nil {
			return err
		}
		if resp.Done {
			break
		}
	}

	s.balancer.Record(addr, time.Since(start))
	return nil
}

func (s *Server) HealthCheck(ctx context.Context, req *pb.HealthCheckRequest) (*pb.HealthCheckResponse, error) {
	return &pb.HealthCheckResponse{
		Status:        "serving",
		UptimeSeconds: int64(time.Since(s.startTime).Seconds()),
	}, nil
}
