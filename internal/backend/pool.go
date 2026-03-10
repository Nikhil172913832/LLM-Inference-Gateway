package backend

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	pb "github.com/darklord/llm-inference-gateway/proto/gateway/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type Status int

const (
	StatusHealthy   Status = iota
	StatusUnhealthy
	StatusDraining
)

type Node struct {
	Addr   string
	Status Status
	conn   *grpc.ClientConn
	client pb.InferenceServiceClient
}

type Pool struct {
	mu     sync.RWMutex
	nodes  map[string]*Node
	logger *slog.Logger
}

func NewPool(addrs []string, logger *slog.Logger) *Pool {
	nodes := make(map[string]*Node, len(addrs))
	for _, addr := range addrs {
		nodes[addr] = &Node{
			Addr:   addr,
			Status: StatusHealthy,
		}
	}
	return &Pool{nodes: nodes, logger: logger}
}

// Connect establishes gRPC connections to all backends.
func (p *Pool) Connect() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	for addr, node := range p.nodes {
		conn, err := grpc.Dial(addr,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(4*1024*1024)),
		)
		if err != nil {
			p.logger.Error("failed to connect to backend", "addr", addr, "error", err)
			node.Status = StatusUnhealthy
			continue
		}
		node.conn = conn
		node.client = pb.NewInferenceServiceClient(conn)
		p.logger.Info("connected to backend", "addr", addr)
	}
	return nil
}

// GetClient returns the gRPC client for a given backend address.
func (p *Pool) GetClient(addr string) (pb.InferenceServiceClient, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	node, ok := p.nodes[addr]
	if !ok {
		return nil, fmt.Errorf("unknown backend: %s", addr)
	}
	if node.client == nil {
		return nil, fmt.Errorf("backend not connected: %s", addr)
	}
	return node.client, nil
}

// RunHealthChecks periodically pings each backend.
func (p *Pool) RunHealthChecks(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.checkAll(ctx)
		}
	}
}

func (p *Pool) checkAll(ctx context.Context) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for addr, node := range p.nodes {
		if node.client == nil {
			continue
		}

		checkCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, err := node.client.HealthCheck(checkCtx, &pb.HealthCheckRequest{})
		cancel()

		if err != nil {
			if node.Status == StatusHealthy {
				p.logger.Warn("backend became unhealthy", "addr", addr, "error", err)
			}
			node.Status = StatusUnhealthy
		} else {
			if node.Status == StatusUnhealthy {
				p.logger.Info("backend recovered", "addr", addr)
			}
			node.Status = StatusHealthy
		}
	}
}

// Close shuts down all connections.
func (p *Pool) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, node := range p.nodes {
		if node.conn != nil {
			node.conn.Close()
		}
	}
}

// Addrs returns all backend addresses.
func (p *Pool) Addrs() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()

	addrs := make([]string, 0, len(p.nodes))
	for addr := range p.nodes {
		addrs = append(addrs, addr)
	}
	return addrs
}
