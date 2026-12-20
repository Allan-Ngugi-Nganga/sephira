package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "sephira.db"))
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
		Project:        "sephira",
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
	hits, truncated, err := st.Search(ctx, "retention dashboard", 5, time.Time{}, time.Time{}, nil)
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
	if hits, _, err = st.Search(ctx, "retention", 5, ts.Add(time.Hour), time.Time{}, nil); err != nil || len(hits) != 0 {
		t.Fatalf("since filter: hits=%d err=%v", len(hits), err)
	}
	if hits, _, err = st.Search(ctx, "retention", 5, time.Time{}, ts.Add(-time.Hour), nil); err != nil || len(hits) != 0 {
		t.Fatalf("until filter: hits=%d err=%v", len(hits), err)
	}
}

func TestSearchNoMatchReturnsEmpty(t *testing.T) {
	st := openTestStore(t)
	hits, truncated, err := st.Search(context.Background(), "nonexistent term", 5, time.Time{}, time.Time{}, nil)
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
	hits, truncated, err := st.Search(ctx, "keyword", 2, time.Time{}, time.Time{}, nil)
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

func TestAuditHashChain(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	first := AuditEntry{
		TS: "2026-12-15T09:00:00Z", Actor: "stdio", Action: "search",
		Scope: "work projects", QueryHash: "qh1", ResultIDs: []string{"e_1", "e_2"},
		ResultCount: 2,
	}
	second := AuditEntry{
		TS: "2026-12-15T09:01:00Z", Actor: "stdio", Action: "search",
		Scope: "", QueryHash: "qh2", ResultIDs: []string{},
	}
	if err := st.AppendAudit(ctx, first); err != nil {
		t.Fatalf("append first: %v", err)
	}
	if err := st.AppendAudit(ctx, second); err != nil {
		t.Fatalf("append second: %v", err)
	}
	rows, err := st.ListAudit(ctx, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	// Newest first.
	if rows[0].Seq != 2 || rows[1].Seq != 1 {
		t.Fatalf("order = seq %d, %d; want 2, 1", rows[0].Seq, rows[1].Seq)
	}
	if rows[1].PrevHash != "" {
		t.Fatalf("first prev_hash = %q, want empty", rows[1].PrevHash)
	}
	if rows[0].PrevHash != rows[1].Hash {
		t.Fatalf("chain broken: prev=%q hash1=%q", rows[0].PrevHash, rows[1].Hash)
	}
	for _, row := range rows {
		rowMap := map[string]any{
			"seq": row.Seq, "ts": row.TS, "actor": row.Actor, "action": row.Action,
			"scope": row.Scope, "query_hash": row.QueryHash, "result_ids": row.ResultIDs,
			"result_count": row.ResultCount, "prev_hash": row.PrevHash,
		}
		canon, err := json.Marshal(rowMap)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		sum := sha256.Sum256(append([]byte(row.PrevHash), canon...))
		if got := hex.EncodeToString(sum[:]); got != row.Hash {
			t.Fatalf("row %d hash = %s, recomputed %s", row.Seq, row.Hash, got)
		}
	}
	if len(rows[0].ResultIDs) != 0 || rows[0].ResultCount != 0 {
		t.Fatalf("second row result ids/count = %v/%d", rows[0].ResultIDs, rows[0].ResultCount)
	}
	limited, err := st.ListAudit(ctx, 1)
	if err != nil || len(limited) != 1 || limited[0].Seq != 2 {
		t.Fatalf("limit=1: %+v, err=%v", limited, err)
	}
}
