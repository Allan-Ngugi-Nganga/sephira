package store

import (
	"context"
	"errors"
	"testing"
)

func factRevisionCount(t *testing.T, st *Store, ctx context.Context, factID string) int {
	t.Helper()
	var n int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM fact_revisions WHERE fact_id = ?`, factID).Scan(&n); err != nil {
		t.Fatalf("count fact revisions: %v", err)
	}
	return n
}

func TestAddFactAppendsRevisionRow(t *testing.T) {
	st, ctx := openFactsTestStore(t)
	ep, err := st.AddEpisode(ctx, Episode{Source: "test", Role: "user", Text: "I prefer Go for backend services."})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	f, err := st.AddFact(ctx, Fact{
		Claim:           "Prefers Go for backend services.",
		Scope:           "preferences",
		SourceEpisodeID: ep.ID,
		ValidFrom:       "2026-01-01",
		Key:             "backend_language",
		EvidenceQuote:   "prefer Go",
	})
	if err != nil {
		t.Fatalf("add fact: %v", err)
	}
	if f.Rev != 1 || f.Key != "backend_language" || f.EvidenceQuote != "prefer Go" {
		t.Fatalf("unexpected fact fields: %+v", f)
	}
	var (
		claim, scope, src, quote, status, validFrom, changedAt, changedBy string
	)
	err = st.db.QueryRowContext(ctx,
		`SELECT claim, scope, source_episode_id, evidence_quote, status, valid_from, changed_at, changed_by
		 FROM fact_revisions WHERE fact_id = ?`, f.ID).
		Scan(&claim, &scope, &src, &quote, &status, &validFrom, &changedAt, &changedBy)
	if err != nil {
		t.Fatalf("read revision row: %v", err)
	}
	if claim != f.Claim || scope != f.Scope || src != ep.ID || quote != "prefer Go" ||
		status != FactActive || validFrom != "2026-01-01" || changedAt == "" || changedBy != "user" {
		t.Fatalf("revision row mismatch: claim=%q scope=%q src=%q quote=%q status=%q validFrom=%q changedAt=%q changedBy=%q",
			claim, scope, src, quote, status, validFrom, changedAt, changedBy)
	}
	if n := factRevisionCount(t, st, ctx, f.ID); n != 1 {
		t.Fatalf("want 1 revision row, got %d", n)
	}
	// ListFacts must read the new columns back.
	listed, err := st.ListFacts(ctx, "preferences", 0)
	if err != nil || len(listed) != 1 {
		t.Fatalf("list facts: %+v err=%v", listed, err)
	}
	if listed[0].Key != f.Key || listed[0].Rev != 1 || listed[0].EvidenceQuote != f.EvidenceQuote {
		t.Fatalf("listed fact lost new fields: %+v", listed[0])
	}
}

func TestAcceptKeyedProposalSupersedeAndConflict(t *testing.T) {
	st, ctx := openFactsTestStore(t)
	ep, err := st.AddEpisode(ctx, Episode{Source: "test", Role: "user", Text: "I use Go, not Ruby."})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	first, err := st.AddFact(ctx, Fact{
		Claim: "Uses Go for backend work.", Scope: "work", SourceEpisodeID: ep.ID,
		Key: "backend_language", EvidenceQuote: "use Go",
	})
	if err != nil {
		t.Fatalf("add first keyed fact: %v", err)
	}

	// Stale expected revision: conflict, proposal stays pending, no new fact.
	stale, err := st.AddProposal(ctx, Proposal{
		Claim: "Uses Rust for backend work.", Scope: "work", SourceEpisodeID: ep.ID,
		Key: "backend_language", EvidenceQuote: "use Go", ExpectedRevision: 0,
	})
	if err != nil {
		t.Fatalf("add stale proposal: %v", err)
	}
	_, err = st.AcceptProposal(ctx, stale.ID)
	var conflict *ErrRevisionConflict
	if !errors.As(err, &conflict) {
		t.Fatalf("want *ErrRevisionConflict, got %T: %v", err, err)
	}
	if !errors.Is(err, &ErrRevisionConflict{}) {
		t.Fatalf("errors.Is should match ErrRevisionConflict: %v", err)
	}
	if conflict.FactID != first.ID || conflict.Key != "backend_language" ||
		conflict.CurrentRev != 1 || conflict.CurrentClaim != first.Claim {
		t.Fatalf("conflict fields mismatch: %+v", conflict)
	}
	pending, err := st.ListProposals(ctx, ProposalPending)
	if err != nil || len(pending) != 1 || pending[0].ID != stale.ID {
		t.Fatalf("proposal should stay pending after conflict: %+v err=%v", pending, err)
	}
	facts, err := st.ListFacts(ctx, "work", 0)
	if err != nil || len(facts) != 1 || facts[0].ID != first.ID {
		t.Fatalf("conflict must not create or change facts: %+v err=%v", facts, err)
	}
	if n := factRevisionCount(t, st, ctx, first.ID); n != 1 {
		t.Fatalf("conflict must not append revisions, got %d", n)
	}

	// Matching expected revision supersedes the old fact and bumps rev.
	ok, err := st.AddProposal(ctx, Proposal{
		Claim: "Uses Go 1.24 for backend work.", Scope: "work", SourceEpisodeID: ep.ID,
		Key: "backend_language", EvidenceQuote: "use Go", ExpectedRevision: 1,
	})
	if err != nil {
		t.Fatalf("add good proposal: %v", err)
	}
	proposals, err := st.ListProposals(ctx, ProposalPending)
	if err != nil || len(proposals) != 2 {
		t.Fatalf("pending proposals: %+v err=%v", proposals, err)
	}
	for _, p := range proposals {
		if p.ID == ok.ID {
			if p.Key != "backend_language" || p.ExpectedRevision != 1 || p.EvidenceQuote != "use Go" {
				t.Fatalf("proposal fields not listed back: %+v", p)
			}
		}
	}
	next, err := st.AcceptProposal(ctx, ok.ID)
	if err != nil {
		t.Fatalf("accept keyed proposal: %v", err)
	}
	if next.ID == first.ID || next.Rev != 2 || next.Key != "backend_language" || next.Status != FactActive {
		t.Fatalf("unexpected superseding fact: %+v", next)
	}
	if next.EvidenceQuote != "use Go" {
		t.Fatalf("new fact lost evidence quote: %+v", next)
	}
	active, err := st.ListFacts(ctx, "work", 0)
	if err != nil || len(active) != 1 || active[0].ID != next.ID || active[0].Rev != 2 {
		t.Fatalf("active facts after supersede: %+v err=%v", active, err)
	}
	var oldStatus, supersededBy string
	if err := st.db.QueryRowContext(ctx, `SELECT status, superseded_by FROM facts WHERE id = ?`, first.ID).
		Scan(&oldStatus, &supersededBy); err != nil {
		t.Fatalf("read old fact: %v", err)
	}
	if oldStatus != FactSuperseded || supersededBy != next.ID {
		t.Fatalf("old fact not superseded: status=%q superseded_by=%q", oldStatus, supersededBy)
	}
	// Old fact: active rev 1 row + superseded change row. New fact: one row.
	if n := factRevisionCount(t, st, ctx, first.ID); n != 2 {
		t.Fatalf("want 2 revision rows for superseded fact, got %d", n)
	}
	if n := factRevisionCount(t, st, ctx, next.ID); n != 1 {
		t.Fatalf("want 1 revision row for new fact, got %d", n)
	}
	var revStatus string
	if err := st.db.QueryRowContext(ctx,
		`SELECT status FROM fact_revisions WHERE fact_id = ? ORDER BY rev DESC LIMIT 1`, first.ID).
		Scan(&revStatus); err != nil {
		t.Fatalf("read superseded revision row: %v", err)
	}
	if revStatus != FactSuperseded {
		t.Fatalf("supersede revision row status = %q, want %q", revStatus, FactSuperseded)
	}

	// A second stale proposal against rev 2 reports the current revision.
	again, err := st.AddProposal(ctx, Proposal{
		Claim: "Uses Zig for backend work.", Scope: "work", SourceEpisodeID: ep.ID,
		Key: "backend_language", ExpectedRevision: 1,
	})
	if err != nil {
		t.Fatalf("add second stale proposal: %v", err)
	}
	_, err = st.AcceptProposal(ctx, again.ID)
	if !errors.As(err, &conflict) {
		t.Fatalf("want *ErrRevisionConflict against rev 2, got %T: %v", err, err)
	}
	if conflict.FactID != next.ID || conflict.CurrentRev != 2 || conflict.CurrentClaim != next.Claim {
		t.Fatalf("second conflict fields mismatch: %+v", conflict)
	}
	pending, _ = st.ListProposals(ctx, ProposalPending)
	if len(pending) != 2 {
		t.Fatalf("conflicting proposals should stay pending: %+v", pending)
	}
}

func TestAcceptKeyedProposalWithoutExistingFact(t *testing.T) {
	st, ctx := openFactsTestStore(t)
	ep := seedFactsEpisode(t, st, ctx)
	p, err := st.AddProposal(ctx, Proposal{
		Claim: "Works in Nairobi.", Scope: "work", SourceEpisodeID: ep.ID,
		Key: "location", ExpectedRevision: 0,
	})
	if err != nil {
		t.Fatalf("add proposal: %v", err)
	}
	f, err := st.AcceptProposal(ctx, p.ID)
	if err != nil {
		t.Fatalf("accept keyed proposal with no existing fact: %v", err)
	}
	if f.Rev != 1 || f.Key != "location" {
		t.Fatalf("want rev 1 keyed fact, got %+v", f)
	}
	if n := factRevisionCount(t, st, ctx, f.ID); n != 1 {
		t.Fatalf("want 1 revision row, got %d", n)
	}
}

func TestFactValidity(t *testing.T) {
	st, ctx := openFactsTestStore(t)
	ep, err := st.AddEpisode(ctx, Episode{Source: "test", Role: "user", Text: "I prefer Go over Python for backend services."})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	quoteFact, err := st.AddFact(ctx, Fact{
		Claim: "Prefers Go for backend services.", Scope: "preferences",
		SourceEpisodeID: ep.ID, EvidenceQuote: "prefer Go over Python",
	})
	if err != nil {
		t.Fatalf("add quote fact: %v", err)
	}
	plain, err := st.AddFact(ctx, Fact{
		Claim: "Likes backend work.", Scope: "preferences", SourceEpisodeID: ep.ID,
	})
	if err != nil {
		t.Fatalf("add plain fact: %v", err)
	}
	staleFact := Fact{
		Claim: "Prefers Rust for backend services.", Scope: "preferences",
		SourceEpisodeID: ep.ID, EvidenceQuote: "prefer Rust",
	}
	orphan := Fact{
		Claim: "Mentions a deleted episode.", Scope: "preferences",
		SourceEpisodeID: "e_missing", EvidenceQuote: "anything",
	}
	cases := []struct {
		name string
		in   Fact
		want string
	}{
		{"quote present", quoteFact, ValidityValid},
		{"empty quote", plain, ValidityValid},
		{"quote missing from episode text", staleFact, ValidityStale},
		{"source episode missing", orphan, ValidityUnverifiable},
	}
	for _, tc := range cases {
		got, err := st.FactValidity(ctx, tc.in)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", tc.name, err)
		}
		if got != tc.want {
			t.Fatalf("%s: validity = %q, want %q", tc.name, got, tc.want)
		}
	}
}
