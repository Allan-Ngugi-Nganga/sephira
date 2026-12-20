package store

import (
	"context"
	"testing"
	"time"
)

const testModel = "test-model"

func addTestEpisode(t *testing.T, st *Store, text string) Episode {
	t.Helper()
	ep, err := st.AddEpisode(context.Background(), Episode{
		Source: "test", Role: "user", Text: text,
		TS: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	return ep
}

func TestPutAndMissingEmbeddings(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	e1 := addTestEpisode(t, st, "one")
	e2 := addTestEpisode(t, st, "two")
	missing, err := st.MissingEmbeddings(ctx, testModel, 10)
	if err != nil || len(missing) != 2 {
		t.Fatalf("missing = %d, err=%v, want 2", len(missing), err)
	}
	if err := st.PutEmbeddings(ctx, testModel, []string{e1.ID}, [][]float32{{1, 0}}); err != nil {
		t.Fatalf("put: %v", err)
	}
	missing, err = st.MissingEmbeddings(ctx, testModel, 10)
	if err != nil || len(missing) != 1 || missing[0].ID != e2.ID {
		t.Fatalf("missing after put = %+v, err=%v", missing, err)
	}
	// A different model still considers both missing.
	missing, err = st.MissingEmbeddings(ctx, "other-model", 10)
	if err != nil || len(missing) != 2 {
		t.Fatalf("missing for other model = %d, err=%v", len(missing), err)
	}
	// Re-putting replaces rather than duplicates.
	if err := st.PutEmbeddings(ctx, testModel, []string{e1.ID}, [][]float32{{0, 1}}); err != nil {
		t.Fatalf("re-put: %v", err)
	}
	missing, err = st.MissingEmbeddings(ctx, testModel, 10)
	if err != nil || len(missing) != 1 {
		t.Fatalf("missing after re-put = %d, err=%v", len(missing), err)
	}
}

func TestSearchVectorSkipsWrongDim(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	e1 := addTestEpisode(t, st, "close")
	e2 := addTestEpisode(t, st, "wrong dim")
	if err := st.PutEmbeddings(ctx, testModel,
		[]string{e1.ID, e2.ID},
		[][]float32{{1, 0, 0}, {1, 0}}); err != nil {
		t.Fatalf("put: %v", err)
	}
	hits, err := st.SearchVector(ctx, testModel, []float32{1, 0, 0}, 10, time.Time{}, time.Time{}, nil)
	if err != nil {
		t.Fatalf("vector search: %v", err)
	}
	if len(hits) != 1 || hits[0].EpisodeID != e1.ID {
		t.Fatalf("hits = %+v, want only %s", hits, e1.ID)
	}
	if hits[0].Score <= 0 || hits[0].Score > 1 {
		t.Fatalf("score = %v, want (0,1]", hits[0].Score)
	}
	// Empty query vector returns nothing.
	hits, err = st.SearchVector(ctx, testModel, nil, 10, time.Time{}, time.Time{}, nil)
	if err != nil || len(hits) != 0 {
		t.Fatalf("nil qvec hits = %+v, err=%v", hits, err)
	}
}

func TestSearchHybridVectorOnlyHit(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	ep := addTestEpisode(t, st, "totally unrelated wording")
	if err := st.PutEmbeddings(ctx, testModel, []string{ep.ID}, [][]float32{{1, 0, 0}}); err != nil {
		t.Fatalf("put: %v", err)
	}
	// FTS finds nothing for "zebra"; the vector leg still returns the episode.
	hits, err := st.SearchHybrid(ctx, "zebra", []float32{1, 0, 0}, testModel, 5, time.Time{}, time.Time{}, nil)
	if err != nil {
		t.Fatalf("hybrid: %v", err)
	}
	if len(hits) != 1 || hits[0].EpisodeID != ep.ID {
		t.Fatalf("hits = %+v, want episode %s", hits, ep.ID)
	}
}

func TestSearchHybridRRFRanksBothAboveOne(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	a := addTestEpisode(t, st, "needle alpha")
	b := addTestEpisode(t, st, "needle beta")
	c := addTestEpisode(t, st, "gamma delta")
	if err := st.PutEmbeddings(ctx, testModel,
		[]string{a.ID, b.ID, c.ID},
		[][]float32{{0, 1, 0}, {1, 0, 0}, {0, 0, 1}}); err != nil {
		t.Fatalf("put: %v", err)
	}
	// FTS ranks a first (a has the term early, b also matches); vector ranks b
	// first and a second. b is ranked by both and must come first.
	hits, err := st.SearchHybrid(ctx, "needle", []float32{1, 0, 0}, testModel, 10, time.Time{}, time.Time{}, nil)
	if err != nil {
		t.Fatalf("hybrid: %v", err)
	}
	if len(hits) < 2 || hits[0].EpisodeID != b.ID {
		t.Fatalf("order = %+v, want %s first", hits, b.ID)
	}
	both := 1.0/61.0 + 1.0/61.0
	foundBoth := false
	for _, h := range hits {
		if h.EpisodeID == b.ID {
			if h.Score > 2.0/62.0 && h.Score <= both+1e-9 {
				foundBoth = true
			}
		}
	}
	if !foundBoth {
		t.Fatalf("b score not RRF fused: %+v", hits)
	}
	// c has a vector but no FTS match and still appears.
	seenC := false
	for _, h := range hits {
		if h.EpisodeID == c.ID {
			seenC = true
		}
	}
	if !seenC {
		t.Fatalf("vector-only hit c missing: %+v", hits)
	}
}

func TestSearchHybridFallsBackToBM25(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	ep := addTestEpisode(t, st, "the needle is here")
	want, _, err := st.Search(ctx, "needle", 5, time.Time{}, time.Time{}, nil)
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	// nil qvec -> unchanged BM25.
	hits, err := st.SearchHybrid(ctx, "needle", nil, testModel, 5, time.Time{}, time.Time{}, nil)
	if err != nil || len(hits) != len(want) || hits[0].EpisodeID != ep.ID || hits[0].Score != want[0].Score {
		t.Fatalf("nil qvec hybrid = %+v, err=%v, want %+v", hits, err, want)
	}
	// Non-nil qvec but no vectors stored for the model -> unchanged BM25.
	hits, err = st.SearchHybrid(ctx, "needle", []float32{1, 0}, testModel, 5, time.Time{}, time.Time{}, nil)
	if err != nil || len(hits) != len(want) || hits[0].Score != want[0].Score {
		t.Fatalf("no-vector hybrid = %+v, err=%v, want %+v", hits, err, want)
	}
}
