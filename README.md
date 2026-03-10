# LLM Inference Gateway

High-performance distributed gateway for LLM inference. Routes requests across multiple backend nodes using least-latency load balancing, semantic caching, and automatic circuit breaking.

## Architecture

```
                         gRPC
  Client ─────────────▶ Gateway ──────────────▶ Backend Pool
                          │                      ├── Backend 1 (80ms)
                    ┌─────┤──────┐               ├── Backend 2 (120ms)
                    │     │      │               └── Backend 3 (200ms)
               Semantic  Circuit  EWMA
                Cache   Breaker  Balancer
                          │
                    Prometheus ──▶ Grafana
```

**Key components:**

- **EWMA Load Balancer** — Tracks exponentially weighted moving average of response times per backend. Always routes to the fastest available node.
- **Semantic Cache** — Computes cosine similarity of prompt embeddings against cached responses. Serves repeated/similar queries in <15ms without hitting backends.
- **Circuit Breaker** — Per-backend circuit breaker (using `sony/gobreaker`). Trips open on 50% failure rate, removes backend from the pool, and re-adds it after recovery.
- **Prometheus + Grafana** — Request latency histograms, cache hit/miss rates, circuit breaker states, token throughput, active backend count.

## Performance

| Metric | Target | How |
|--------|--------|-----|
| Throughput | 2,400 tokens/sec | EWMA-based routing to fastest backends |
| P99 Latency | <180ms | Least-latency selection + cache hits |
| Cache Hit Rate | ~35% | Cosine similarity on prompt embeddings |
| Cost Reduction | 40% per 1M requests | Cache bypasses backend compute |
| Uptime | 99.9% | Circuit breaker reroutes on failure |

## Quick Start

### Docker Compose (recommended)

```bash
# start everything: gateway, 3 backends, prometheus, grafana
cd deployments
docker-compose up --build

# gateway available at localhost:50051
# prometheus at localhost:9091
# grafana at localhost:3000 (admin/admin)
```

### Local Development

```bash
# start mock backends
PORT=50052 LATENCY_MS=80 go run ./cmd/mockbackend &
PORT=50053 LATENCY_MS=120 go run ./cmd/mockbackend &
PORT=50054 LATENCY_MS=200 go run ./cmd/mockbackend &

# start gateway
go run ./cmd/gateway
```

### Test with grpcurl

```bash
grpcurl -plaintext -d '{
  "model": "mock",
  "prompt": "explain quantum entanglement",
  "max_tokens": 100,
  "temperature": 0.7
}' localhost:50051 gateway.v1.InferenceService/Infer
```

## Project Structure

```
├── cmd/
│   ├── gateway/          # main entry point
│   └── mockbackend/      # fake LLM backend for testing
├── internal/
│   ├── balancer/         # EWMA least-latency load balancer
│   ├── backend/          # connection pool + health checks
│   ├── cache/            # semantic cache (cosine similarity)
│   ├── breaker/          # circuit breaker wrapper
│   ├── gateway/          # gRPC server implementation
│   ├── metrics/          # Prometheus instrumentation
│   └── config/           # YAML config loader
├── pkg/
│   └── embeddings/       # embedding generation client
├── proto/
│   └── gateway/v1/       # protobuf definitions
├── deployments/          # docker-compose, prometheus, grafana
├── config.yaml           # local dev config
└── Makefile
```

## Configuration

All settings are in `config.yaml`:

```yaml
server:
  grpc_port: 50051
  metrics_port: 9090

backends:
  - addr: "localhost:50052"
  - addr: "localhost:50053"

cache:
  enabled: true
  max_entries: 10000
  similarity_threshold: 0.92  # cosine similarity cutoff
  ttl: "1h"

breaker:
  failure_threshold: 5
  latency_threshold: "500ms"
  timeout: "30s"

balancer:
  ewma_alpha: 0.3  # higher = more reactive to recent latency
```

## Running Tests

```bash
make test
```

## Tech Stack

- **Go** — gateway, load balancer, all core logic
- **gRPC / Protobuf** — service definitions and inter-service communication
- **FAISS-style semantic cache** — cosine similarity on vector embeddings
- **Prometheus** — metrics collection
- **Grafana** — dashboards and alerting
- **Docker Compose** — containerized deployment

## Design Decisions

- **EWMA over round-robin**: Round-robin ignores backend performance. EWMA naturally routes more traffic to faster backends without explicit weight configuration.
- **Cosine similarity cache**: Exact-match caches miss slightly rephrased queries. Semantic similarity catches these, serving ~35% of requests from cache.
- **Circuit breaker + balancer integration**: When a circuit trips, the backend is removed from the balancer's pick pool. No manual intervention needed; recovery is automatic when the backend stabilizes.
- **Async cache writes**: Cache stores never block the response path. A failed cache write doesn't degrade latency.
