package embed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPEmbedderRequestAndParse(t *testing.T) {
	var gotPath, gotAuth string
	var gotReq embedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			t.Errorf("decode request: %v", err)
		}
		json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"embedding": []float32{1, 0, 0}},
				{"embedding": []float32{0, 1, 0}},
			},
		})
	}))
	defer srv.Close()

	e := NewHTTPEmbedder(srv.URL+"/v1/", "test-model", "secret")
	if e.Model() != "test-model" {
		t.Fatalf("Model() = %q", e.Model())
	}
	vecs, err := e.Embed(context.Background(), []string{"hello", "world"})
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	if gotPath != "/v1/embeddings" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer secret" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if gotReq.Model != "test-model" || len(gotReq.Input) != 2 || gotReq.Input[1] != "world" {
		t.Fatalf("request = %+v", gotReq)
	}
	if len(vecs) != 2 || len(vecs[0]) != 3 || vecs[1][1] != 1 {
		t.Fatalf("vectors = %v", vecs)
	}
}

func TestHTTPEmbedderErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer srv.Close()
	e := NewHTTPEmbedder(srv.URL, "m", "")
	if _, err := e.Embed(context.Background(), []string{"x"}); err == nil {
		t.Fatal("expected error on 500")
	}

	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{}})
	}))
	defer srv2.Close()
	e2 := NewHTTPEmbedder(srv2.URL, "m", "")
	if _, err := e2.Embed(context.Background(), []string{"x"}); err == nil {
		t.Fatal("expected error on vector count mismatch")
	}
}

func TestFromEnv(t *testing.T) {
	t.Setenv("SEPHIRA_EMBED", "")
	t.Setenv("SEPHIRA_EMBED_URL", "")
	t.Setenv("SEPHIRA_EMBED_MODEL", "")
	if e := FromEnv(); e == nil || e.Model() != "local/potion-base-8M" {
		t.Fatalf("FromEnv default = %#v, want the bundled local model", e)
	}
	// A URL without a model falls back to the bundled model too.
	t.Setenv("SEPHIRA_EMBED_URL", "http://localhost:11434/v1")
	if e := FromEnv(); e == nil || e.Model() != "local/potion-base-8M" {
		t.Fatalf("FromEnv with url only = %#v", e)
	}
	t.Setenv("SEPHIRA_EMBED_MODEL", "nomic-embed-text")
	if e := FromEnv(); e == nil || e.Model() != "nomic-embed-text" {
		t.Fatalf("FromEnv = %#v", e)
	}
	t.Setenv("SEPHIRA_EMBED", "off")
	if FromEnv() != nil {
		t.Fatal("SEPHIRA_EMBED=off must disable embeddings")
	}
}
