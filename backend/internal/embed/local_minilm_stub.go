//go:build !ORT

package embed

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

// Stub for builds without the ORT tag: the local MiniLM embedder
// needs hugot's ONNX Runtime backend (CGO + -tags ORT). The rest of
// the engine — including the NIM client and every stage — builds
// and tests without it.

type LocalConfig struct {
	ModelDir    string
	OnnxLibPath string
	ModelName   string
}

func LocalConfigFromEnv() LocalConfig {
	dir := os.Getenv("ATLAS_EMBED_MODEL_PATH")
	if dir == "" {
		dir = os.Getenv("HYPERNEXUS_EMBED_MODEL_PATH")
	}
	if dir == "" {
		dir = "models/all-MiniLM-L6-v2"
	}
	if filepath.Base(dir) == "model.onnx" {
		dir = filepath.Dir(dir)
	}
	return LocalConfig{ModelDir: dir, OnnxLibPath: os.Getenv("ATLAS_ORT_LIB"), ModelName: "all-MiniLM-L6-v2"}
}

type LocalMiniLMClient struct{}

func NewLocalMiniLMClient(cfg LocalConfig) (*LocalMiniLMClient, error) {
	return nil, errors.New("local MiniLM embedder not compiled in: rebuild with CGO_ENABLED=1 go build -tags ORT")
}

func (c *LocalMiniLMClient) Model() string { return "all-MiniLM-L6-v2" }

func (c *LocalMiniLMClient) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	return nil, errors.New("local MiniLM embedder not compiled in: rebuild with -tags ORT")
}

func (c *LocalMiniLMClient) Close() error { return nil }
