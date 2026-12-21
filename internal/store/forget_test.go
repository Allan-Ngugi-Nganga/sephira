package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestForgetEpisodeRemovesDerivedData(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	ts := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	ep, err := st.AddEpisode(ctx, Episode{Source: "test", Role: "user", TS: ts, Scope: "projects", Text: "zebra confidential plan"})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	keep, err := st.AddEpisode(ctx, Episode{Source: "test", Role: "user", TS: ts.Add(time.Minute), Scope: "work", Text: "keep this note"})
	if err != nil {
		t.Fatalf("add keep episode: %v", err)
	}
	fact, err := st.AddFact(ctx, Fact{Claim: "Zebra fact.", Scope: "projects", SourceEpisodeID: ep.ID})
	if err != nil {
		t.Fatalf("add fact: %v", err)
	}
	if err := st.PutEmbeddings(ctx, "test-model", []string{ep.ID}, [][]float32{{1, 2, 3}}); err != nil {
		t.Fatalf("put embeddings: %v", err)
	}
	if _, err := st.AddProposal(ctx, Proposal{Claim: "Zebra proposal.", Scope: "projects", SourceEpisodeID: ep.ID}); err != nil {
		t.Fatalf("add proposal: %v", err)
	}

	kind, found, err := st.Forget(ctx, ep.ID, "cli")
	if err != nil || !found || kind != TombstoneEpisode {
		t.Fatalf("Forget = %q %v %v", kind, found, err)
	}
	if _, err := st.GetEpisode(ctx, ep.ID); err == nil {
		t.Fatalf("episode still readable after forget")
	}
	if _, err := st.GetEpisode(ctx, keep.ID); err != nil {
		t.Fatalf("unrelated episode removed: %v", err)
	}
	hits, _, err := st.Search(ctx, "zebra", 10, time.Time{}, time.Time{}, nil)
	if err != nil || len(hits) != 0 {
		t.Fatalf("search after forget = %d hits, err %v", len(hits), err)
	}
	var emb int
	if err := st.db.QueryRowContext(ctx, `SELECT count(*) FROM embeddings WHERE episode_id = ?`, ep.ID).Scan(&emb); err != nil || emb != 0 {
		t.Fatalf("embeddings left = %d, err %v", emb, err)
	}
	if facts, err := st.ListFacts(ctx, "projects", 0); err != nil || len(facts) != 0 {
		t.Fatalf("derived facts left = %v, err %v", facts, err)
	}
	var revs int
	if err := st.db.QueryRowContext(ctx, `SELECT count(*) FROM fact_revisions WHERE fact_id = ?`, fact.ID).Scan(&revs); err != nil || revs != 0 {
		t.Fatalf("fact revisions left = %d, err %v", revs, err)
	}
	var props int
	if err := st.db.QueryRowContext(ctx, `SELECT count(*) FROM proposals WHERE source_episode_id = ?`, ep.ID).Scan(&props); err != nil || props != 0 {
		t.Fatalf("proposals left = %d, err %v", props, err)
	}

	tombs, err := st.ListTombstones(ctx)
	if err != nil || len(tombs) != 2 {
		t.Fatalf("tombstones = %v, err %v", tombs, err)
	}
	got := map[string]string{}
	for _, tm := range tombs {
		got[tm.Kind] = tm.ID
	}
	if got[TombstoneEpisode] != ep.ID || got[TombstoneFact] != fact.ID {
		t.Fatalf("tombstones = %v", tombs)
	}

	rows, err := st.ListAudit(ctx, 1)
	if err != nil || len(rows) != 1 {
		t.Fatalf("audit = %v, err %v", rows, err)
	}
	a := rows[0]
	if a.Action != "forget" || a.Actor != "cli" || a.Scope != "projects" || a.ResultCount != 2 || len(a.ResultIDs) != 0 {
		t.Fatalf("audit row = %+v", a)
	}
	for _, r := range rows {
		if containsString(r.ResultIDs, ep.ID) || containsString(r.ResultIDs, fact.ID) {
			t.Fatalf("audit row carries forgotten ids: %+v", r)
		}
	}

	// Already gone: found=false, nothing changes.
	kind, found, err = st.Forget(ctx, ep.ID, "cli")
	if err != nil || found {
		t.Fatalf("second Forget = %q %v %v", kind, found, err)
	}
}

func TestForgetFact(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	ep, err := st.AddEpisode(ctx, Episode{Source: "test", Role: "user", TS: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC), Scope: "work", Text: "source episode"})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	fact, err := st.AddFact(ctx, Fact{Claim: "Standalone fact.", Scope: "work", SourceEpisodeID: ep.ID})
	if err != nil {
		t.Fatalf("add fact: %v", err)
	}
	kind, found, err := st.Forget(ctx, fact.ID, "cli")
	if err != nil || !found || kind != TombstoneFact {
		t.Fatalf("Forget fact = %q %v %v", kind, found, err)
	}
	if _, err := st.GetEpisode(ctx, ep.ID); err != nil {
		t.Fatalf("forgetting a fact must not remove its source episode: %v", err)
	}
	if facts, err := st.ListFacts(ctx, "work", 0); err != nil || len(facts) != 0 {
		t.Fatalf("facts left = %v, err %v", facts, err)
	}
	tombs, _ := st.ListTombstones(ctx)
	if len(tombs) != 1 || tombs[0].Kind != TombstoneFact || tombs[0].ID != fact.ID {
		t.Fatalf("tombstones = %v", tombs)
	}
	rows, _ := st.ListAudit(ctx, 1)
	if len(rows) != 1 || rows[0].Action != "forget" || rows[0].ResultCount != 1 {
		t.Fatalf("audit = %+v", rows)
	}
}

func TestApplyTombstones(t *testing.T) {
	ctx := context.Background()
	a, err := Open(ctx, filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatalf("open a: %v", err)
	}
	defer a.Close()
	b, err := Open(ctx, filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatalf("open b: %v", err)
	}
	defer b.Close()

	ts := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	ep, err := a.AddEpisode(ctx, Episode{Source: "test", Role: "user", TS: ts, Scope: "work", Text: "gone soon"})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	fact, err := a.AddFact(ctx, Fact{Claim: "Also gone.", Scope: "work", SourceEpisodeID: ep.ID})
	if err != nil {
		t.Fatalf("add fact: %v", err)
	}
	// b holds a copy, as a hosted account would after an earlier sync.
	if ok, err := b.ImportEpisode(ctx, ep); err != nil || !ok {
		t.Fatalf("import episode b: %v %v", ok, err)
	}
	if ok, err := b.ImportFact(ctx, fact); err != nil || !ok {
		t.Fatalf("import fact b: %v %v", ok, err)
	}
	if _, _, err := a.Forget(ctx, ep.ID, "cli"); err != nil {
		t.Fatalf("forget a: %v", err)
	}
	tombs, err := a.ListTombstones(ctx)
	if err != nil || len(tombs) != 2 {
		t.Fatalf("tombstones = %v err %v", tombs, err)
	}
	// Removing the episode cascades to the fact that cites it, so the episode
	// tombstone counts as one removal and the fact tombstone finds nothing left.
	removed, err := b.ApplyTombstones(ctx, tombs)
	if err != nil || removed != 1 {
		t.Fatalf("ApplyTombstones = %d, err %v", removed, err)
	}
	if _, err := b.GetEpisode(ctx, ep.ID); err == nil {
		t.Fatalf("episode still in b")
	}
	if facts, _ := b.ListFacts(ctx, "work", 0); len(facts) != 0 {
		t.Fatalf("facts left in b: %v", facts)
	}
	if removed, err := b.ApplyTombstones(ctx, tombs); err != nil || removed != 0 {
		t.Fatalf("second ApplyTombstones = %d, err %v", removed, err)
	}
	if _, err := b.ApplyTombstones(ctx, []Tombstone{{ID: "x", Kind: "boundary"}}); err == nil {
		t.Fatalf("unknown tombstone kind accepted")
	}
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
