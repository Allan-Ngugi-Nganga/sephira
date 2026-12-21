package mcp

import (
	"context"
	"testing"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/embed/local"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// The bundled embedder needs no configuration: index episodes with it, then a
// query with no keyword overlap still finds the similar episode.
func TestSearchMemoryHybridWithBundledEmbedder(t *testing.T) {
	s := newTestServer(t)
	ctx := context.Background()
	s.embedder = local.Default()
	texts := []string{"a small cat sleeps on the mat", "quarterly tax filings for the company"}
	var ids []string
	for _, text := range texts {
		ep, err := testDB(t, s).AddEpisode(ctx, store.Episode{Source: "test", Role: "user", TS: time.Now().UTC(), Text: text})
		if err != nil {
			t.Fatalf("add: %v", err)
		}
		ids = append(ids, ep.ID)
	}
	vecs, err := local.Default().Embed(ctx, texts)
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	if err := testDB(t, s).PutEmbeddings(ctx, local.ModelName, ids, vecs); err != nil {
		t.Fatalf("put: %v", err)
	}
	out, err := s.HandleSearch(ctx, SearchInput{Query: "kitten playing with yarn"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if out.Retrieval != "hybrid" {
		t.Fatalf("retrieval = %q, want hybrid", out.Retrieval)
	}
	if len(out.Matches) == 0 || out.Matches[0].EpisodeID != ids[0] {
		t.Fatalf("vector match missing: %+v", out.Matches)
	}
}
