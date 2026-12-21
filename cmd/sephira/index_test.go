package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func fakeEmbedServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		data := make([]map[string]any, len(req.Input))
		for i := range req.Input {
			data[i] = map[string]any{"embedding": []float32{1, 0, 0}}
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestIndexCLIWritesAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "index.db")
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for _, text := range []string{"first episode", "second episode", "third episode"} {
		if _, err := st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", Text: text}); err != nil {
			t.Fatalf("add: %v", err)
		}
	}
	st.Close()

	srv := fakeEmbedServer(t)
	t.Setenv("SEPHIRA_EMBED_URL", srv.URL)
	t.Setenv("SEPHIRA_EMBED_MODEL", "test-model")
	t.Setenv("SEPHIRA_EMBED_API_KEY", "")

	var out bytes.Buffer
	if err := runIndex(ctx, []string{"-db", path, "-batch", "2"}, &out); err != nil {
		t.Fatalf("index: %v", err)
	}
	if !strings.Contains(out.String(), "embedded 3 episodes (model test-model)") {
		t.Fatalf("output = %q", out.String())
	}

	st, err = store.Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st.Close()
	missing, err := st.MissingEmbeddings(ctx, "test-model", 10)
	if err != nil || len(missing) != 0 {
		t.Fatalf("missing after index = %d, err=%v", len(missing), err)
	}

	out.Reset()
	if err := runIndex(ctx, []string{"-db", path}, &out); err != nil {
		t.Fatalf("second index: %v", err)
	}
	if !strings.Contains(out.String(), "embedded 0 episodes (model test-model)") {
		t.Fatalf("second output = %q", out.String())
	}
}

func TestIndexCLIRequiresEmbedConfig(t *testing.T) {
	t.Setenv("SEPHIRA_EMBED_URL", "")
	t.Setenv("SEPHIRA_EMBED_MODEL", "")
	t.Setenv("SEPHIRA_EMBED", "off")
	var out bytes.Buffer
	err := runIndex(context.Background(), []string{"-db", filepath.Join(t.TempDir(), "x.db")}, &out)
	if err == nil {
		t.Fatal("expected error with SEPHIRA_EMBED=off")
	}
	if !strings.Contains(err.Error(), "SEPHIRA_EMBED=off") {
		t.Fatalf("error %q does not mention SEPHIRA_EMBED=off", err)
	}
}

func TestIndexCLIUsesBundledLocalModel(t *testing.T) {
	t.Setenv("SEPHIRA_EMBED_URL", "")
	t.Setenv("SEPHIRA_EMBED_MODEL", "")
	t.Setenv("SEPHIRA_EMBED", "")
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "local.db")
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for _, text := range []string{"the cat sat on the mat", "a kitten is a small cat", "quarterly tax filings"} {
		if _, err := st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", Text: text}); err != nil {
			t.Fatalf("add: %v", err)
		}
	}
	st.Close()
	var out bytes.Buffer
	if err := runIndex(ctx, []string{"-db", path}, &out); err != nil {
		t.Fatalf("index with bundled model: %v", err)
	}
	if !strings.Contains(out.String(), "embedded 3 episodes (model local/potion-base-8M)") {
		t.Fatalf("output = %q", out.String())
	}
	st, err = store.Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st.Close()
	missing, err := st.MissingEmbeddings(ctx, "local/potion-base-8M", 10)
	if err != nil || len(missing) != 0 {
		t.Fatalf("missing after local index = %d, err=%v", len(missing), err)
	}
}
