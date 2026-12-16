package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "tether.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestEpisodeRoundTrip(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	ts := time.Date(2026, 12, 15, 9, 12, 40, 0, time.UTC)
	in := Episode{
		Source:         "claude-code",
		Role:           "assistant",
		TS:             ts,
		Text:           "Keep the retention dashboard read-only for managers.",
		ConversationID: "c_1",
		Project:        "tether",
	}
	out, err := st.AddEpisode(ctx, in)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if out.ID == "" || !strings.HasPrefix(out.ID, "e_") {
		t.Fatalf("id not generated: %q", out.ID)
	}
	got, err := st.GetEpisode(ctx, out.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Text != in.Text || got.Source != in.Source || got.Role != in.Role ||
		got.ConversationID != in.ConversationID || got.Project != in.Project ||
		!got.TS.Equal(ts) {
		t.Fatalf("round trip mismatch: %+v", got)
	}
	// Re-adding identical content is idempotent.
	again, err := st.AddEpisode(ctx, in)
	if err != nil {
		t.Fatalf("add again: %v", err)
	}
	if again.ID != out.ID {
		t.Fatalf("expected stable id, got %s want %s", again.ID, out.ID)
	}
}

func TestSearchFindsSeededEpisode(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	ts := time.Date(2026, 12, 15, 9, 12, 40, 0, time.UTC)
	ep, err := st.AddEpisode(ctx, Episode{
		Source: "claude-code",
		Role:   "assistant",
		TS:     ts,
		Text:   "Keep the retention dashboard read-only for managers; write actions belong on the Today tab.",
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	hits, truncated, err := st.Search(ctx, "retention dashboard", 5, time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(hits) != 1 || truncated {
		t.Fatalf("got %d hits truncated=%v", len(hits), truncated)
	}
	if hits[0].EpisodeID != ep.ID || hits[0].TS != "2026-12-15T09:12:40Z" {
		t.Fatalf("unexpected hit: %+v", hits[0])
	}
	if hits[0].Score <= 0 || hits[0].Score > 1 {
		t.Fatalf("score out of range: %v", hits[0].Score)
	}
	// Time bounds exclude the episode.
	if hits, _, err = st.Search(ctx, "retention", 5, ts.Add(time.Hour), time.Time{}); err != nil || len(hits) != 0 {
		t.Fatalf("since filter: hits=%d err=%v", len(hits), err)
	}
	if hits, _, err = st.Search(ctx, "retention", 5, time.Time{}, ts.Add(-time.Hour)); err != nil || len(hits) != 0 {
		t.Fatalf("until filter: hits=%d err=%v", len(hits), err)
	}
}

func TestSearchNoMatchReturnsEmpty(t *testing.T) {
	st := openTestStore(t)
	hits, truncated, err := st.Search(context.Background(), "nonexistent term", 5, time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(hits) != 0 || truncated {
		t.Fatalf("expected empty, got %d truncated=%v", len(hits), truncated)
	}
}

func TestSearchTruncated(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, err := st.AddEpisode(ctx, Episode{
			Source: "hermes", Role: "user", TS: time.Now().UTC(),
			Text: "shared keyword alpha message " + string(rune('a'+i)),
		}); err != nil {
			t.Fatalf("add: %v", err)
		}
	}
	hits, truncated, err := st.Search(ctx, "keyword", 2, time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(hits) != 2 || !truncated {
		t.Fatalf("got %d hits truncated=%v", len(hits), truncated)
	}
}

func TestBuildFTSQuery(t *testing.T) {
	got := BuildFTSQuery(`  foo "bar baz"  OR-1 `)
	want := `"foo" AND """bar" AND "baz""" AND "OR-1"`
	if got != want {
		t.Fatalf("got %s want %s", got, want)
	}
	if BuildFTSQuery("   ") != "" {
		t.Fatal("expected empty query")
	}
}
