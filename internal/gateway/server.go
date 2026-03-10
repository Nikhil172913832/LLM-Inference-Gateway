package gateway

import (
	"context"
	"log/slog"
	"time"

	pb "github.com/darklord/llm-inference-gateway/proto/gateway/v1"
	"google.golang.org/grpc"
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
	startTime time.Time
	logger    *slog.Logger
}

func NewServer(balancer BackendPicker, logger *slog.Logger) *Server {
	return &Server{
		balancer:  balancer,
		startTime: time.Now(),
		logger:    logger,
	}
}

func (s *Server) Infer(ctx context.Context, req *pb.InferRequest) (*pb.InferResponse, error) {
	if req.Prompt == "" {
		return nil, status.Error(codes.InvalidArgument, "prompt cannot be empty")
	}

	start := time.Now()

	// pick a backend
	addr, err := s.balancer.Pick()
	if err != nil {
		s.logger.Error("no backends available", "error", err)
		return nil, status.Error(codes.Unavailable, "no healthy backends")
	}

	// dial the backend and forward
	conn, err := grpc.Dial(addr, grpc.WithInsecure())
	if err != nil {
		s.logger.Error("failed to connect to backend", "addr", addr, "error", err)
		return nil, status.Error(codes.Internal, "backend connection failed")
	}
	defer conn.Close()

	client := pb.NewInferenceServiceClient(conn)
	resp, err := client.Infer(ctx, req)
	if err != nil {
		s.logger.Error("backend inference failed", "addr", addr, "error", err)
		return nil, status.Error(codes.Internal, "inference failed")
	}

	latency := time.Since(start)
	s.balancer.Record(addr, latency)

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

	conn, err := grpc.Dial(addr, grpc.WithInsecure())
	if err != nil {
		return status.Error(codes.Internal, "backend connection failed")
	}
	defer conn.Close()

	start := time.Now()
	client := pb.NewInferenceServiceClient(conn)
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
