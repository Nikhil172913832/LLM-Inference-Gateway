package config

import (
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server   ServerConfig    `yaml:"server"`
	Backends []BackendConfig `yaml:"backends"`
	Cache    CacheConfig     `yaml:"cache"`
	Breaker  BreakerConfig   `yaml:"breaker"`
	Balancer BalancerConfig  `yaml:"balancer"`
}

type ServerConfig struct {
	GRPCPort    int `yaml:"grpc_port"`
	MetricsPort int `yaml:"metrics_port"`
}

type BackendConfig struct {
	Addr string `yaml:"addr"`
}

type CacheConfig struct {
	Enabled            bool    `yaml:"enabled"`
	MaxEntries         int     `yaml:"max_entries"`
	SimilarityThreshold float64 `yaml:"similarity_threshold"`
	TTL                string  `yaml:"ttl"`
	EmbeddingDim       int     `yaml:"embedding_dim"`
	EmbeddingEndpoint  string  `yaml:"embedding_endpoint"`
}

type BreakerConfig struct {
	FailureThreshold int    `yaml:"failure_threshold"`
	LatencyThreshold string `yaml:"latency_threshold"`
	Timeout          string `yaml:"timeout"`
	HalfOpenRequests int    `yaml:"half_open_requests"`
}

type BalancerConfig struct {
	EWMAAlpha float64 `yaml:"ewma_alpha"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	cfg := &Config{}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}

	// defaults
	if cfg.Server.GRPCPort == 0 {
		cfg.Server.GRPCPort = 50051
	}
	if cfg.Server.MetricsPort == 0 {
		cfg.Server.MetricsPort = 9090
	}
	if cfg.Balancer.EWMAAlpha == 0 {
		cfg.Balancer.EWMAAlpha = 0.3
	}
	if cfg.Cache.MaxEntries == 0 {
		cfg.Cache.MaxEntries = 10000
	}
	if cfg.Cache.SimilarityThreshold == 0 {
		cfg.Cache.SimilarityThreshold = 0.92
	}
	if cfg.Cache.EmbeddingDim == 0 {
		cfg.Cache.EmbeddingDim = 384
	}

	return cfg, nil
}

func (c *CacheConfig) GetTTL() time.Duration {
	d, err := time.ParseDuration(c.TTL)
	if err != nil {
		return time.Hour
	}
	return d
}

func (b *BreakerConfig) GetLatencyThreshold() time.Duration {
	d, err := time.ParseDuration(b.LatencyThreshold)
	if err != nil {
		return 500 * time.Millisecond
	}
	return d
}

func (b *BreakerConfig) GetTimeout() time.Duration {
	d, err := time.ParseDuration(b.Timeout)
	if err != nil {
		return 30 * time.Second
	}
	return d
}
