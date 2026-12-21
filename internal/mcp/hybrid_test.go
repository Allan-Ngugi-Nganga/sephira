package mcp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

type fakeEmbedder struct {
	model string
	vec   []float32
	err   error
}

func (f fakeEmbedder) Model() string { return f.model }
func (f fakeEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = f.vec
	}
	return out, nil
}

func TestSearchMemoryKeywordFallbackWithoutEmbedder(t *testing.T) {
	s := newTestServer(t)
	ctx := context.Background()
	if _, err := testDB(t, s).AddEpisode(ctx, store.Episode{
		Source: "test", Role: "user", TS: time.Now().UTC(), Text: "retention dashboard notes",
	}); err != nil {
		t.Fatalf("add: %v", err)
	}
	out, err := s.HandleSearch(ctx, SearchInput{Query: "retention"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if out.Retrieval != "keyword" {
		t.Fatalf("retrieval = %q, want keyword", out.Retrieval)
	}
	if len(out.Matches) != 1 {
		t.Fatalf("matches = %d, want 1", len(out.Matches))
	}
}

func TestSearchMemoryKeywordFallbackWhenEmbedderFails(t *testing.T) {
	s := newTestServer(t)
	s.embedder = fakeEmbedder{model: "m", err: errors.New("endpoint down")}
	ctx := context.Background()
	if _, err := testDB(t, s).AddEpisode(ctx, store.Episode{
		Source: "test", Role: "user", TS: time.Now().UTC(), Text: "retention dashboard notes",
	}); err != nil {
		t.Fatalf("add: %v", err)
	}
	out, err := s.HandleSearch(ctx, SearchInput{Query: "retention"})
	if err != nil {
		t.Fatalf("embedding failure must not fail search: %v", err)
	}
	if out.Retrieval != "keyword" || len(out.Matches) != 1 {
		t.Fatalf("output = %+v", out)
	}
}

func TestSearchMemoryHybridUsesVectors(t *testing.T) {
	s := newTestServer(t)
	s.embedder = fakeEmbedder{model: "m", vec: []float32{1, 0}}
	ctx := context.Background()
	ep, err := testDB(t, s).AddEpisode(ctx, store.Episode{
		Source: "test", Role: "user", TS: time.Now().UTC(), Text: "unrelated wording",
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if err := testDB(t, s).PutEmbeddings(ctx, "m", []string{ep.ID}, [][]float32{{1, 0}}); err != nil {
		t.Fatalf("put: %v", err)
	}
	out, err := s.HandleSearch(ctx, SearchInput{Query: "zebra"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if out.Retrieval != "hybrid" || len(out.Matches) != 1 || out.Matches[0].EpisodeID != ep.ID {
		t.Fatalf("output = %+v", out)
	}
}
