package store

import (
	"context"
	"testing"
	"time"
)

func addScopedEpisode(t *testing.T, st *Store, text, scope string) Episode {
	t.Helper()
	ep, err := st.AddEpisode(context.Background(), Episode{
		Source: "test", Role: "user", Scope: scope, Text: text,
		TS: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	return ep
}

func TestEpisodeScopeDefaultsToWork(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	// AddEpisode with an empty scope stores work.
	ep, err := st.AddEpisode(ctx, Episode{Source: "test", Role: "user", Text: "no scope given"})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	got, err := st.GetEpisode(ctx, ep.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Scope != "work" {
		t.Fatalf("scope = %q, want work", got.Scope)
	}

	// The column default itself is work for rows written without a scope.
	if _, err := st.db.ExecContext(ctx,
		`INSERT INTO episodes(id, source, role, ts, text) VALUES ('e_raw', 'test', 'user', '2026-12-15T09:00:00Z', 'raw row')`); err != nil {
		t.Fatalf("raw insert: %v", err)
	}
	raw, err := st.GetEpisode(ctx, "e_raw")
	if err != nil {
		t.Fatalf("get raw: %v", err)
	}
	if raw.Scope != "work" {
		t.Fatalf("migration default scope = %q, want work", raw.Scope)
	}

	// An explicit scope round-trips.
	p, err := st.AddEpisode(ctx, Episode{Source: "test", Role: "user", Scope: "projects", Text: "project note"})
	if err != nil {
		t.Fatalf("add projects: %v", err)
	}
	got, err = st.GetEpisode(ctx, p.ID)
	if err != nil {
		t.Fatalf("get projects: %v", err)
	}
	if got.Scope != "projects" {
		t.Fatalf("scope = %q, want projects", got.Scope)
	}
}

func TestScopedSearchFiltersBM25(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	w := addScopedEpisode(t, st, "shared keyword work episode", "work")
	p := addScopedEpisode(t, st, "shared keyword projects episode", "projects")

	hits, _, err := st.Search(ctx, "keyword", 10, time.Time{}, time.Time{}, []string{"work"})
	if err != nil {
		t.Fatalf("search work: %v", err)
	}
	if len(hits) != 1 || hits[0].EpisodeID != w.ID || hits[0].Scope != "work" {
		t.Fatalf("work-filtered hits = %+v, want only %s", hits, w.ID)
	}
	hits, _, err = st.Search(ctx, "keyword", 10, time.Time{}, time.Time{}, []string{"projects"})
	if err != nil {
		t.Fatalf("search projects: %v", err)
	}
	if len(hits) != 1 || hits[0].EpisodeID != p.ID || hits[0].Scope != "projects" {
		t.Fatalf("projects-filtered hits = %+v, want only %s", hits, p.ID)
	}
	// nil and empty filters return every scope.
	for _, scopes := range [][]string{nil, {}} {
		hits, _, err = st.Search(ctx, "keyword", 10, time.Time{}, time.Time{}, scopes)
		if err != nil || len(hits) != 2 {
			t.Fatalf("unscoped %v hits = %+v, err=%v, want 2", scopes, hits, err)
		}
	}
	// A scope with no episodes yields an empty result and no error.
	hits, _, err = st.Search(ctx, "keyword", 10, time.Time{}, time.Time{}, []string{"voice"})
	if err != nil || len(hits) != 0 {
		t.Fatalf("voice-filtered hits = %+v, err=%v, want empty", hits, err)
	}
}

func TestScopedSearchVectorFilters(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	w := addScopedEpisode(t, st, "close work", "work")
	p := addScopedEpisode(t, st, "close projects", "projects")
	if err := st.PutEmbeddings(ctx, testModel,
		[]string{w.ID, p.ID},
		[][]float32{{1, 0, 0}, {1, 0, 0}}); err != nil {
		t.Fatalf("put: %v", err)
	}
	hits, err := st.SearchVector(ctx, testModel, []float32{1, 0, 0}, 10, time.Time{}, time.Time{}, []string{"work"})
	if err != nil {
		t.Fatalf("vector search: %v", err)
	}
	if len(hits) != 1 || hits[0].EpisodeID != w.ID || hits[0].Scope != "work" {
		t.Fatalf("work-filtered vector hits = %+v, want only %s", hits, w.ID)
	}
	hits, err = st.SearchVector(ctx, testModel, []float32{1, 0, 0}, 10, time.Time{}, time.Time{}, nil)
	if err != nil || len(hits) != 2 {
		t.Fatalf("unscoped vector hits = %+v, err=%v, want 2", hits, err)
	}
	hits, err = st.SearchVector(ctx, testModel, []float32{1, 0, 0}, 10, time.Time{}, time.Time{}, []string{"voice"})
	if err != nil || len(hits) != 0 {
		t.Fatalf("voice-filtered vector hits = %+v, err=%v, want empty", hits, err)
	}
}

func TestScopedSearchHybridFiltersBothLegs(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	w := addScopedEpisode(t, st, "needle alpha", "work")
	p := addScopedEpisode(t, st, "needle beta", "projects")
	if err := st.PutEmbeddings(ctx, testModel,
		[]string{w.ID, p.ID},
		[][]float32{{1, 0}, {1, 0}}); err != nil {
		t.Fatalf("put: %v", err)
	}
	hits, err := st.SearchHybrid(ctx, "needle", []float32{1, 0}, testModel, 10, time.Time{}, time.Time{}, []string{"work"})
	if err != nil {
		t.Fatalf("hybrid: %v", err)
	}
	if len(hits) != 1 || hits[0].EpisodeID != w.ID || hits[0].Scope != "work" {
		t.Fatalf("work-filtered hybrid hits = %+v, want only %s", hits, w.ID)
	}
	// Vector-only leg is filtered too: the projects episode has no FTS match
	// but does have a vector.
	vo := addScopedEpisode(t, st, "unrelated wording", "projects")
	if err := st.PutEmbeddings(ctx, testModel, []string{vo.ID}, [][]float32{{1, 0}}); err != nil {
		t.Fatalf("put vector-only: %v", err)
	}
	hits, err = st.SearchHybrid(ctx, "needle", []float32{1, 0}, testModel, 10, time.Time{}, time.Time{}, []string{"work"})
	if err != nil {
		t.Fatalf("hybrid vector leg: %v", err)
	}
	for _, h := range hits {
		if h.EpisodeID == p.ID || h.EpisodeID == vo.ID {
			t.Fatalf("projects episode leaked into work hybrid: %+v", hits)
		}
	}
	hits, err = st.SearchHybrid(ctx, "needle", []float32{1, 0}, testModel, 10, time.Time{}, time.Time{}, nil)
	if err != nil || len(hits) != 3 {
		t.Fatalf("unscoped hybrid hits = %d, err=%v, want 3", len(hits), err)
	}
	// A scope with no episodes yields no hits from either leg.
	hits, err = st.SearchHybrid(ctx, "needle", []float32{1, 0}, testModel, 10, time.Time{}, time.Time{}, []string{"voice"})
	if err != nil || len(hits) != 0 {
		t.Fatalf("voice-filtered hybrid hits = %+v, err=%v, want empty", hits, err)
	}
}
