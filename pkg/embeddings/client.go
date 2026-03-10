package embeddings

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"time"
)

type Client interface {
	Embed(ctx context.Context, text string) ([]float32, error)
	Dim() int
}

// HTTPClient calls an external embedding API endpoint.
type HTTPClient struct {
	endpoint   string
	httpClient *http.Client
	dim        int
}

type embedRequest struct {
	Text string `json:"text"`
}

type embedResponse struct {
	Embedding []float32 `json:"embedding"`
}

func NewHTTPClient(endpoint string, dim int) *HTTPClient {
	return &HTTPClient{
		endpoint: endpoint,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
		dim: dim,
	}
}

func (c *HTTPClient) Embed(ctx context.Context, text string) ([]float32, error) {
	body, err := json.Marshal(embedRequest{Text: text})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embedding request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("embedding endpoint returned %d", resp.StatusCode)
	}

	var result embedResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	return result.Embedding, nil
}

func (c *HTTPClient) Dim() int {
	return c.dim
}

// HashEmbedder generates deterministic pseudo-embeddings from text.
// Useful for testing without a real embedding model.
type HashEmbedder struct {
	dim int
}

func NewHashEmbedder(dim int) *HashEmbedder {
	return &HashEmbedder{dim: dim}
}

func (h *HashEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	vec := make([]float32, h.dim)

	// simple hash-based embedding: not semantically meaningful
	// but deterministic and good enough for testing the cache logic
	for i, ch := range text {
		idx := (i*31 + int(ch)*17) % h.dim
		if idx < 0 {
			idx = -idx
		}
		vec[idx] += float32(ch) / 128.0
	}

	// normalize to unit vector for cosine similarity
	normalize(vec)
	return vec, nil
}

func (h *HashEmbedder) Dim() int {
	return h.dim
}

func normalize(vec []float32) {
	var norm float64
	for _, v := range vec {
		norm += float64(v) * float64(v)
	}
	norm = math.Sqrt(norm)
	if norm == 0 {
		return
	}
	for i := range vec {
		vec[i] = float32(float64(vec[i]) / norm)
	}
}
