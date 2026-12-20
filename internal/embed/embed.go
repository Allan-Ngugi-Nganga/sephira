// Package embed computes dense embeddings for episode text using an optional
// OpenAI-compatible HTTP endpoint (Ollama, TEI, vLLM, OpenAI).
package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Embedder turns texts into vectors. Implementations must return one vector
// per input text, in the same order.
type Embedder interface {
	Model() string
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// HTTPEmbedder calls an OpenAI-compatible /embeddings endpoint.
type HTTPEmbedder struct {
	baseURL string
	model   string
	apiKey  string
	client  *http.Client
}

// NewHTTPEmbedder builds an embedder for baseURL (the base that has
// /embeddings below it, e.g. http://localhost:11434/v1). apiKey may be empty.
func NewHTTPEmbedder(baseURL, model, apiKey string) *HTTPEmbedder {
	return &HTTPEmbedder{
		baseURL: strings.TrimRight(baseURL, "/"),
		model:   model,
		apiKey:  apiKey,
		client:  &http.Client{Timeout: 30 * time.Second},
	}
}

// Model returns the embedding model name.
func (e *HTTPEmbedder) Model() string { return e.model }

type embedRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type embedResponse struct {
	Data []struct {
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

// Embed posts texts to {base}/embeddings and parses data[i].embedding.
func (e *HTTPEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	body, err := json.Marshal(embedRequest{Model: e.model, Input: texts})
	if err != nil {
		return nil, fmt.Errorf("encode embed request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.baseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("embed request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if e.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.apiKey)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embed request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("embed endpoint: %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	var out embedResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode embed response: %w", err)
	}
	if len(out.Data) != len(texts) {
		return nil, fmt.Errorf("embed endpoint returned %d vectors for %d inputs", len(out.Data), len(texts))
	}
	vecs := make([][]float32, len(out.Data))
	for i, d := range out.Data {
		if len(d.Embedding) == 0 {
			return nil, errors.New("embed endpoint returned an empty vector")
		}
		vecs[i] = d.Embedding
	}
	return vecs, nil
}

// FromEnv returns an HTTPEmbedder configured by SEPHIRA_EMBED_URL,
// SEPHIRA_EMBED_MODEL and optional SEPHIRA_EMBED_API_KEY, or nil when either
// required variable is unset.
func FromEnv() Embedder {
	base := strings.TrimSpace(os.Getenv("SEPHIRA_EMBED_URL"))
	model := strings.TrimSpace(os.Getenv("SEPHIRA_EMBED_MODEL"))
	if base == "" || model == "" {
		return nil
	}
	return NewHTTPEmbedder(base, model, strings.TrimSpace(os.Getenv("SEPHIRA_EMBED_API_KEY")))
}
