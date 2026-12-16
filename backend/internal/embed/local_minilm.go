//go:build ORT

package embed

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/knights-analytics/hugot"
	"github.com/knights-analytics/hugot/options"
	"github.com/knights-analytics/hugot/pipelines"
)

// LocalMiniLMClient is the production embedder per Robert's
// Dec 16, 2026 ruling (a): mirror the HyperNexus kernel — local
// all-MiniLM-L6-v2 ONNX via hugot, in-process, no network, no key.
//
// The kernel's implementation is go/internal/memorystore/
// local_embed.go on pink (verified by the HyperNexus lane); this is
// the same approach behind atlas's embed.Client seam, pinned to
// hugot v0.7.0 (the newest hugot whose go directive matches this
// module's Go 1.25 — v0.8+ would force a toolchain bump on the
// whole engine for one dependency).
//
// Model files (model.onnx + tokenizer.json) live in the model
// directory; the ONNX Runtime shared library is located via
// ATLAS_ORT_LIB or hugot's default search.
//
// Build note: hugot's ORT backend is behind the ORT build tag and
// CGO. Build the enrich command with:
//
//	CGO_ENABLED=1 go build -tags ORT ./cmd/enrich
type LocalMiniLMClient struct {
	session  *hugot.Session
	pipeline *pipelines.FeatureExtractionPipeline
}

// LocalConfig configures the local embedder.
type LocalConfig struct {
	ModelDir    string // directory holding model.onnx + tokenizer.json
	OnnxLibPath string // optional path to libonnxruntime.so/.dll (or its directory)
	ModelName   string
}

// LocalConfigFromEnv reads:
//
//	HYPERNEXUS_EMBED_MODEL_PATH (the kernel's knob; a directory, or
//	a direct path to model.onnx whose directory holds tokenizer.json)
//	ATLAS_EMBED_MODEL_PATH (atlas-specific override, wins if set)
//	ATLAS_ORT_LIB (optional ONNX Runtime library path)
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
	return LocalConfig{
		ModelDir:    dir,
		OnnxLibPath: os.Getenv("ATLAS_ORT_LIB"),
		ModelName:   "all-MiniLM-L6-v2",
	}
}

func NewLocalMiniLMClient(cfg LocalConfig) (*LocalMiniLMClient, error) {
	if _, err := os.Stat(filepath.Join(cfg.ModelDir, "model.onnx")); err != nil {
		return nil, fmt.Errorf("model.onnx not found in %s: %w", cfg.ModelDir, err)
	}
	if _, err := os.Stat(filepath.Join(cfg.ModelDir, "tokenizer.json")); err != nil {
		return nil, fmt.Errorf("tokenizer.json not found in %s: %w", cfg.ModelDir, err)
	}
	var opts []options.WithOption
	if cfg.OnnxLibPath != "" {
		opts = append(opts, options.WithOnnxLibraryPath(cfg.OnnxLibPath))
	}
	session, err := hugot.NewORTSession(opts...)
	if err != nil {
		return nil, fmt.Errorf("create hugot ORT session: %w", err)
	}
	pipeline, err := hugot.NewPipeline(session, hugot.FeatureExtractionConfig{
		ModelPath: cfg.ModelDir,
		Name:      "atlas-embeddings",
	})
	if err != nil {
		_ = session.Destroy()
		return nil, fmt.Errorf("create feature-extraction pipeline: %w", err)
	}
	return &LocalMiniLMClient{session: session, pipeline: pipeline}, nil
}

func (c *LocalMiniLMClient) Model() string { return "all-MiniLM-L6-v2" }

// Embed runs the pipeline in-process. hugot's feature-extraction
// pipeline applies the model's pooling and returns one 384-dim
// vector per input for all-MiniLM-L6-v2.
func (c *LocalMiniLMClient) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	out, err := c.pipeline.RunPipeline(texts)
	if err != nil {
		return nil, err
	}
	if len(out.Embeddings) != len(texts) {
		return nil, fmt.Errorf("local embedder returned %d vectors for %d inputs", len(out.Embeddings), len(texts))
	}
	return out.Embeddings, nil
}

func (c *LocalMiniLMClient) Close() error {
	if c.session != nil {
		return c.session.Destroy()
	}
	return nil
}
