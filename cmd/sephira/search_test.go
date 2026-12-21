package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func TestSearchCLIScopeAndTime(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "search.db")
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	workTS := time.Date(2026, 1, 15, 9, 0, 0, 0, time.UTC)
	projTS := time.Date(2026, 6, 15, 9, 0, 0, 0, time.UTC)
	work, err := st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", TS: workTS, Scope: "work", Text: "sharedword alpha work"})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	proj, err := st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", TS: projTS, Scope: "projects", Text: "sharedword beta projects"})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	_ = st.Close()

	var out bytes.Buffer
	if err := runSearch(ctx, []string{"-db", path, "-scope", "work", "sharedword"}, &out); err != nil {
		t.Fatalf("scoped search: %v", err)
	}
	if !strings.Contains(out.String(), work.ID) || strings.Contains(out.String(), proj.ID) {
		t.Fatalf("scoped output = %q", out.String())
	}

	out.Reset()
	if err := runSearch(ctx, []string{"-db", path, "-scope", "work,projects", "-since", "2026-03-01T00:00:00Z", "sharedword"}, &out); err != nil {
		t.Fatalf("since search: %v", err)
	}
	if strings.Contains(out.String(), work.ID) || !strings.Contains(out.String(), proj.ID) {
		t.Fatalf("since output = %q", out.String())
	}

	out.Reset()
	if err := runSearch(ctx, []string{"-db", path, "-until", "2026-02-01T00:00:00Z", "sharedword"}, &out); err != nil {
		t.Fatalf("until search: %v", err)
	}
	if !strings.Contains(out.String(), work.ID) || strings.Contains(out.String(), proj.ID) {
		t.Fatalf("until output = %q", out.String())
	}

	if err := runSearch(ctx, []string{"-db", path, "-scope", "nonsense", "sharedword"}, &out); err == nil || !strings.Contains(err.Error(), "identity, work, voice, preferences or projects") {
		t.Fatalf("unknown scope err = %v", err)
	}
	if err := runSearch(ctx, []string{"-db", path, "-since", "yesterday", "sharedword"}, &out); err == nil || !strings.Contains(err.Error(), "invalid -since") {
		t.Fatalf("bad since err = %v", err)
	}
	if err := runSearch(ctx, []string{"-db", path, "-since", "2026-06-01T00:00:00Z", "-until", "2026-01-01T00:00:00Z", "sharedword"}, &out); err == nil {
		t.Fatalf("inverted range accepted")
	}
}
