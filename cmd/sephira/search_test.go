package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func seedSearchStore(t *testing.T, ctx context.Context, path string) string {
	t.Helper()
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ep, err := st.AddEpisode(ctx, store.Episode{
		Source: "test",
		Role:   "user",
		Text:   "the needle is in this episode",
	})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	if _, err := st.AddEpisode(ctx, store.Episode{
		Source: "other",
		Role:   "assistant",
		Text:   "unrelated text about haystacks",
	}); err != nil {
		t.Fatalf("add second episode: %v", err)
	}
	return ep.ID
}

func TestSearchCLIMatch(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "search.db")
	id := seedSearchStore(t, ctx, path)

	var out bytes.Buffer
	if err := runSearch(ctx, []string{"-db", path, "needle"}, &out); err != nil {
		t.Fatalf("search: %v", err)
	}
	got := out.String()
	for _, want := range []string{id, "test", "user", "the needle is in this episode"} {
		if !strings.Contains(got, want) {
			t.Fatalf("search output missing %q: %q", want, got)
		}
	}
	if strings.Contains(got, "haystacks") {
		t.Fatalf("search output included non-matching hit: %q", got)
	}
}

func TestSearchCLINoMatch(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "search.db")
	seedSearchStore(t, ctx, path)

	var out bytes.Buffer
	if err := runSearch(ctx, []string{"-db", path, "zebra"}, &out); err != nil {
		t.Fatalf("search no match: %v", err)
	}
	if !strings.Contains(out.String(), "no matches") {
		t.Fatalf("no-match output: %q", out.String())
	}
}

func TestSearchCLIJSONLimit(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "search.db")
	seedSearchStore(t, ctx, path)
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	for _, text := range []string{"another needle here", "a third needle"} {
		if _, err := st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", Text: text}); err != nil {
			t.Fatalf("add episode: %v", err)
		}
	}
	st.Close()

	var out bytes.Buffer
	if err := runSearch(ctx, []string{"-db", path, "-json", "-limit", "1", "needle"}, &out); err != nil {
		t.Fatalf("search json: %v", err)
	}
	var hits []store.Hit
	if err := json.Unmarshal(out.Bytes(), &hits); err != nil {
		t.Fatalf("decode json %q: %v", out.String(), err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %d, want 1", len(hits))
	}
	if hits[0].EpisodeID == "" || hits[0].TS == "" {
		t.Fatalf("hit missing fields: %+v", hits[0])
	}
}

func TestSearchCLIAuditRow(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "search.db")
	id := seedSearchStore(t, ctx, path)

	var out bytes.Buffer
	if err := runSearch(ctx, []string{"-db", path, "needle"}, &out); err != nil {
		t.Fatalf("search: %v", err)
	}
	if err := runSearch(ctx, []string{"-db", path, "zebra"}, &out); err != nil {
		t.Fatalf("search no match: %v", err)
	}

	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer st.Close()
	rows, err := st.ListAudit(ctx, 0)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("audit rows = %d, want 2", len(rows))
	}
	// Newest first: the no-match search, then the match.
	miss, hit := rows[0], rows[1]
	for _, r := range rows {
		if r.Action != "search" {
			t.Fatalf("audit action = %q, want search", r.Action)
		}
		if r.QueryHash == "" {
			t.Fatalf("audit query_hash empty: %+v", r)
		}
	}
	if miss.ResultCount != 0 || len(miss.ResultIDs) != 0 {
		t.Fatalf("no-match audit row: %+v", miss)
	}
	if hit.ResultCount != 1 || len(hit.ResultIDs) != 1 || hit.ResultIDs[0] != id {
		t.Fatalf("match audit row: %+v", hit)
	}
	if miss.QueryHash == hit.QueryHash {
		t.Fatalf("distinct queries share a query_hash")
	}
}
