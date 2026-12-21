package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestImportIdempotent(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "import.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	ts := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)

	ep := Episode{ID: "e_imported1", Source: "test", Role: "user", TS: ts, Scope: "work", Text: "imported episode about zebra"}
	ins, err := st.ImportEpisode(ctx, ep)
	if err != nil || !ins {
		t.Fatalf("first episode import: %v %v", ins, err)
	}
	if ins, err := st.ImportEpisode(ctx, ep); err != nil || ins {
		t.Fatalf("second episode import: %v %v", ins, err)
	}
	got, err := st.GetEpisode(ctx, ep.ID)
	if err != nil || got.Text != ep.Text || got.Scope != "work" || !got.TS.Equal(ts) {
		t.Fatalf("stored episode = %+v, err %v", got, err)
	}

	f := Fact{ID: "f_imported1", Claim: "Imported fact.", Scope: "work", SourceEpisodeID: ep.ID, ValidFrom: "2026-12-01", Key: "k1"}
	if ins, err := st.ImportFact(ctx, f); err != nil || !ins {
		t.Fatalf("first fact import: %v %v", ins, err)
	}
	if ins, err := st.ImportFact(ctx, f); err != nil || ins {
		t.Fatalf("second fact import: %v %v", ins, err)
	}
	facts, err := st.ListFacts(ctx, "work", 0)
	if err != nil || len(facts) != 1 || facts[0].ID != f.ID || facts[0].Key != "k1" {
		t.Fatalf("facts = %+v, err %v", facts, err)
	}
	if _, err := st.ImportFact(ctx, Fact{ID: "f_bad", Claim: "x", Scope: "work", SourceEpisodeID: ep.ID, Status: FactRejected}); err == nil {
		t.Fatalf("rejected status imported")
	}

	b := Boundary{ID: "b_imported1", Rule: "Never mention zebra.", Scope: "work", CreatedAt: "2026-12-01T00:00:00Z"}
	if ins, err := st.ImportBoundary(ctx, b); err != nil || !ins {
		t.Fatalf("first boundary import: %v %v", ins, err)
	}
	if ins, err := st.ImportBoundary(ctx, b); err != nil || ins {
		t.Fatalf("second boundary import: %v %v", ins, err)
	}
	bs, err := st.ActiveBoundariesFor(ctx, "work")
	if err != nil || len(bs) != 1 || bs[0].Rule != b.Rule || bs[0].CreatedAt != b.CreatedAt {
		t.Fatalf("boundaries = %+v, err %v", bs, err)
	}

	// Validation.
	if _, err := st.ImportEpisode(ctx, Episode{Source: "x", Role: "user", Text: "no id"}); err == nil {
		t.Fatalf("episode without id accepted")
	}
	if _, err := st.ImportFact(ctx, Fact{Claim: "x", Scope: "work", SourceEpisodeID: ep.ID}); err == nil {
		t.Fatalf("fact without id accepted")
	}
	if _, err := st.ImportBoundary(ctx, Boundary{Rule: "no id"}); err == nil {
		t.Fatalf("boundary without id accepted")
	}

	all, err := st.AllEpisodes(ctx)
	if err != nil || len(all) != 1 || all[0].ID != ep.ID {
		t.Fatalf("AllEpisodes = %+v, err %v", all, err)
	}
}
