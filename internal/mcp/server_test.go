package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "sephira.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return &Server{store: st}
}

func TestSearchMemoryNoMatch(t *testing.T) {
	s := newTestServer(t)
	ctx := context.Background()
	out, err := s.HandleSearch(ctx, SearchInput{Query: "nothing here", Scopes: []string{"work", "projects"}})
	if err != nil {
		t.Fatalf("no-match must not error: %v", err)
	}
	if out.Matches == nil || len(out.Matches) != 0 {
		t.Fatalf("expected empty non-nil matches, got %#v", out.Matches)
	}
	if out.Query != "nothing here" || out.Truncated {
		t.Fatalf("unexpected output: %+v", out)
	}
	// Every search call is audited, including one that returns nothing.
	rows, err := testDB(t, s).ListAudit(ctx, 0)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("audit rows = %d, want 1", len(rows))
	}
	row := rows[0]
	qs := sha256.Sum256([]byte("nothing here"))
	if row.Actor != "stdio" || row.Action != "search" || row.Scope != "work projects" {
		t.Fatalf("audit row = %+v", row)
	}
	if row.QueryHash != hex.EncodeToString(qs[:]) {
		t.Fatalf("query_hash = %q, want %x", row.QueryHash, qs)
	}
	if row.ResultCount != 0 || len(row.ResultIDs) != 0 || row.ResultIDs == nil {
		t.Fatalf("empty result audit = %+v", row)
	}
}

func TestSearchMemoryFindsEpisode(t *testing.T) {
	s := newTestServer(t)
	ctx := context.Background()
	ep, err := testDB(t, s).AddEpisode(ctx, store.Episode{
		Source: "claude-code",
		Role:   "assistant",
		TS:     time.Date(2026, 12, 15, 9, 12, 40, 0, time.UTC),
		Text:   "Keep the retention dashboard read-only for managers.",
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	out, err := s.HandleSearch(ctx, SearchInput{Query: "retention dashboard"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(out.Matches) != 1 {
		t.Fatalf("got %d matches", len(out.Matches))
	}
	m := out.Matches[0]
	if m.EpisodeID != ep.ID || m.Source != "claude-code" || m.Role != "assistant" ||
		m.TS != "2026-12-15T09:12:40Z" || m.Text != ep.Text {
		t.Fatalf("unexpected match: %+v", m)
	}
}

func TestSearchMemorySnippetCap(t *testing.T) {
	s := newTestServer(t)
	ctx := context.Background()
	long := "needle " + strings.Repeat("x", 900)
	if _, err := testDB(t, s).AddEpisode(ctx, store.Episode{
		Source: "hermes", Role: "user", TS: time.Now().UTC(), Text: long,
	}); err != nil {
		t.Fatalf("add: %v", err)
	}
	out, err := s.HandleSearch(ctx, SearchInput{Query: "needle", Limit: 1})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(out.Matches) != 1 || len([]rune(out.Matches[0].Text)) != 500 {
		t.Fatalf("snippet not capped: len=%d", len([]rune(out.Matches[0].Text)))
	}
}

func TestSearchMemoryValidation(t *testing.T) {
	s := newTestServer(t)
	ctx := context.Background()
	for _, in := range []SearchInput{
		{Query: ""},
		{Query: strings.Repeat("a", 201)},
		{Query: "ok", Since: "not-a-time"},
		{Query: "ok", Since: "2026-12-17T00:00:00Z", Until: "2026-12-01T00:00:00Z"},
	} {
		if _, err := s.HandleSearch(ctx, in); err == nil {
			t.Fatalf("expected error for %+v", in)
		}
	}
}

// testDB returns the SQLite backing store for tests that seed it directly.
func testDB(t *testing.T, s *Server) *store.Store {
	t.Helper()
	st, ok := s.store.(*store.Store)
	if !ok {
		t.Fatalf("test store is not SQLite")
	}
	return st
}
