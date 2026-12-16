// Package embed is the Atlas Engine's embedding client.
//
// Per Robert's NIM-only ruling (SOAK v2), embeddings come from an
// NVIDIA NIM-hosted embedder API — either NVIDIA's hosted endpoint
// (https://integrate.api.nvidia.com/v1) or a self-hosted NIM
// container; both expose the same OpenAI-compatible
// POST /embeddings surface. No other embedding provider exists in
// this codebase, and no API key is ever stored: it is read from the
// environment at runtime.
package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

// Client is the seam the enrichment stage depends on. Tests
// substitute a fake; production uses NIMClient.
type Client interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	Model() string
}

// Config for the NIM embedder. Zero values get the defaults in
// ConfigFromEnv.
type Config struct {
	BaseURL   string // e.g. https://integrate.api.nvidia.com/v1
	APIKey    string
	Model     string // e.g. nvidia/nv-embedqa-e5-v5
	InputType string // "passage" for corpus embedding, "query" for search
	Truncate  string // "END" (NIM rejects over-length input otherwise)
}

// ConfigFromEnv builds a Config from the environment:
//
//	ATLAS_NIM_BASE_URL  (default https://integrate.api.nvidia.com/v1)
//	ATLAS_EMBED_MODEL   (default nvidia/nv-embedqa-e5-v5)
//	NVIDIA_API_KEY or NIM_API_KEY (required for the hosted endpoint;
//	a keyless self-hosted NIM may leave it empty)
func ConfigFromEnv() Config {
	base := os.Getenv("ATLAS_NIM_BASE_URL")
	if base == "" {
		base = "https://integrate.api.nvidia.com/v1"
	}
	model := os.Getenv("ATLAS_EMBED_MODEL")
	if model == "" {
		model = "nvidia/nv-embedqa-e5-v5"
	}
	key := os.Getenv("NVIDIA_API_KEY")
	if key == "" {
		key = os.Getenv("NIM_API_KEY")
	}
	return Config{
		BaseURL:   base,
		APIKey:    key,
		Model:     model,
		InputType: "passage",
		Truncate:  "END",
	}
}

// NIMClient calls a NIM embeddings endpoint.
type NIMClient struct {
	cfg  Config
	http *http.Client
}

func NewNIMClient(cfg Config) *NIMClient {
	return &NIMClient{cfg: cfg, http: &http.Client{Timeout: 120 * time.Second}}
}

func (c *NIMClient) Model() string { return c.cfg.Model }

// RateLimitError is returned on HTTP 429. The enrichment stage
// treats it the way the deleted Python pipeline did: stop the
// batch, keep what was committed.
type RateLimitError struct{ Body string }

func (e *RateLimitError) Error() string { return "embedder rate limited (429): " + e.Body }

type embeddingsRequest struct {
	Input     []string `json:"input"`
	Model     string   `json:"model"`
	InputType string   `json:"input_type,omitempty"`
	Truncate  string   `json:"truncate,omitempty"`
}

type embeddingsResponse struct {
	Data []struct {
		Embedding []float32 `json:"embedding"`
		Index     int       `json:"index"`
	} `json:"data"`
}

// Embed embeds a batch of texts in one request and returns the
// vectors in input order.
func (c *NIMClient) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	payload, err := json.Marshal(embeddingsRequest{
		Input:     texts,
		Model:     c.cfg.Model,
		InputType: c.cfg.InputType,
		Truncate:  c.cfg.Truncate,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+"/embeddings", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, &RateLimitError{Body: string(body)}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("embedder HTTP %d: %s", resp.StatusCode, string(body))
	}
	var decoded embeddingsResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, fmt.Errorf("decode embeddings response: %w", err)
	}
	if len(decoded.Data) != len(texts) {
		return nil, fmt.Errorf("embedder returned %d vectors for %d inputs", len(decoded.Data), len(texts))
	}
	out := make([][]float32, len(texts))
	for _, d := range decoded.Data {
		if d.Index < 0 || d.Index >= len(texts) {
			return nil, fmt.Errorf("embedder returned out-of-range index %d", d.Index)
		}
		out[d.Index] = d.Embedding
	}
	return out, nil
}
