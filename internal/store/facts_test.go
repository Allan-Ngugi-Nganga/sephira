package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func openFactsTestStore(t *testing.T) (*Store, context.Context) {
	t.Helper()
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "facts.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, ctx
}

func seedFactsEpisode(t *testing.T, st *Store, ctx context.Context) Episode {
	t.Helper()
	ep, err := st.AddEpisode(ctx, Episode{Source: "test", Role: "user", Text: "seed episode"})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	return ep
}

func TestFactsAddListActiveOnly(t *testing.T) {
	st, ctx := openFactsTestStore(t)
	ep := seedFactsEpisode(t, st, ctx)

	f1, err := st.AddFact(ctx, Fact{Claim: "Older work claim", Scope: "work", SourceEpisodeID: ep.ID, ValidFrom: "2026-01-01"})
	if err != nil {
		t.Fatalf("add fact 1: %v", err)
	}
	if !strings.HasPrefix(f1.ID, "f_") || f1.Status != FactActive {
		t.Fatalf("unexpected fact record: %+v", f1)
	}
	f2, err := st.AddFact(ctx, Fact{Claim: "Newer work claim", Scope: "work", SourceEpisodeID: ep.ID, ValidFrom: "2026-02-01"})
	if err != nil {
		t.Fatalf("add fact 2: %v", err)
	}
	if f2.ID == f1.ID {
		t.Fatal("fact ids must be distinct")
	}
	other, err := st.AddFact(ctx, Fact{Claim: "Preference claim", Scope: "preferences", SourceEpisodeID: ep.ID, ValidFrom: "2026-03-01"})
	if err != nil {
		t.Fatalf("add fact 3: %v", err)
	}
	if _, err := st.AddFact(ctx, Fact{Claim: "Superseded claim", Scope: "work", SourceEpisodeID: ep.ID, Status: FactSuperseded}); err != nil {
		t.Fatalf("add superseded fact: %v", err)
	}
	if _, err := st.AddFact(ctx, Fact{Claim: "Rejected claim", Scope: "work", SourceEpisodeID: ep.ID, Status: FactRejected}); err != nil {
		t.Fatalf("add rejected fact: %v", err)
	}

	work, err := st.ListFacts(ctx, "work", 0)
	if err != nil {
		t.Fatalf("list work facts: %v", err)
	}
	if len(work) != 2 {
		t.Fatalf("want 2 active work facts, got %d: %+v", len(work), work)
	}
	if work[0].ID != f2.ID || work[1].ID != f1.ID {
		t.Fatalf("want newest first [%s %s], got [%s %s]", f2.ID, f1.ID, work[0].ID, work[1].ID)
	}
	limited, err := st.ListFacts(ctx, "work", 1)
	if err != nil || len(limited) != 1 || limited[0].ID != f2.ID {
		t.Fatalf("limit 1: %+v err=%v", limited, err)
	}
	prefs, err := st.ListFacts(ctx, "preferences", 0)
	if err != nil || len(prefs) != 1 || prefs[0].ID != other.ID {
		t.Fatalf("preferences: %+v err=%v", prefs, err)
	}
	all, err := st.ListFacts(ctx, "", 0)
	if err != nil || len(all) != 3 {
		t.Fatalf("all scopes: %d err=%v", len(all), err)
	}
	none, err := st.ListFacts(ctx, "voice", 0)
	if err != nil || none == nil || len(none) != 0 {
		t.Fatalf("empty scope: %#v err=%v", none, err)
	}
}

func TestProposalAcceptReject(t *testing.T) {
	st, ctx := openFactsTestStore(t)
	ep := seedFactsEpisode(t, st, ctx)

	p1, err := st.AddProposal(ctx, Proposal{Claim: "Prefers Go for backend services.", Scope: "preferences", SourceEpisodeID: ep.ID})
	if err != nil {
		t.Fatalf("add proposal: %v", err)
	}
	if !strings.HasPrefix(p1.ID, "p_") || p1.Status != ProposalPending {
		t.Fatalf("unexpected proposal: %+v", p1)
	}
	if p1.CreatedAt == "" || p1.ExpiresAt == "" {
		t.Fatalf("proposal timestamps missing: %+v", p1)
	}
	pending, err := st.ListProposals(ctx, ProposalPending)
	if err != nil || len(pending) != 1 || pending[0].ID != p1.ID {
		t.Fatalf("pending proposals: %+v err=%v", pending, err)
	}
	// A proposal alone never creates a fact.
	if facts, err := st.ListFacts(ctx, "", 0); err != nil || len(facts) != 0 {
		t.Fatalf("facts before accept: %+v err=%v", facts, err)
	}

	fact, err := st.AcceptProposal(ctx, p1.ID)
	if err != nil {
		t.Fatalf("accept proposal: %v", err)
	}
	if !strings.HasPrefix(fact.ID, "f_") || fact.Status != FactActive {
		t.Fatalf("accepted fact: %+v", fact)
	}
	if fact.Claim != p1.Claim || fact.Scope != p1.Scope || fact.SourceEpisodeID != ep.ID {
		t.Fatalf("accepted fact does not match proposal: %+v", fact)
	}
	facts, err := st.ListFacts(ctx, "preferences", 0)
	if err != nil || len(facts) != 1 || facts[0].ID != fact.ID {
		t.Fatalf("facts after accept: %+v err=%v", facts, err)
	}
	pending, _ = st.ListProposals(ctx, ProposalPending)
	if len(pending) != 0 {
		t.Fatalf("accepted proposal still pending: %+v", pending)
	}
	accepted, _ := st.ListProposals(ctx, ProposalAccepted)
	if len(accepted) != 1 || accepted[0].ID != p1.ID {
		t.Fatalf("accepted list: %+v", accepted)
	}
	// Re-accepting must fail and must not create a second fact or change status.
	if _, err := st.AcceptProposal(ctx, p1.ID); err == nil {
		t.Fatal("accepting a non-pending proposal should fail")
	}
	facts, _ = st.ListFacts(ctx, "", 0)
	if len(facts) != 1 {
		t.Fatalf("failed accept created extra fact: %+v", facts)
	}
	accepted, _ = st.ListProposals(ctx, ProposalAccepted)
	if len(accepted) != 1 {
		t.Fatalf("failed accept corrupted status: %+v", accepted)
	}

	p2, err := st.AddProposal(ctx, Proposal{Claim: "Another pending claim.", Scope: "work", SourceEpisodeID: ep.ID})
	if err != nil {
		t.Fatalf("add proposal 2: %v", err)
	}
	if err := st.RejectProposal(ctx, p2.ID); err != nil {
		t.Fatalf("reject proposal: %v", err)
	}
	facts, _ = st.ListFacts(ctx, "", 0)
	if len(facts) != 1 {
		t.Fatalf("reject created a fact: %+v", facts)
	}
	rejected, _ := st.ListProposals(ctx, ProposalRejected)
	if len(rejected) != 1 || rejected[0].ID != p2.ID {
		t.Fatalf("rejected list: %+v", rejected)
	}
	if err := st.RejectProposal(ctx, p2.ID); err == nil {
		t.Fatal("rejecting a non-pending proposal should fail")
	}
	if _, err := st.AcceptProposal(ctx, p2.ID); err == nil {
		t.Fatal("accepting a rejected proposal should fail")
	}
	rejected, _ = st.ListProposals(ctx, ProposalRejected)
	if len(rejected) != 1 {
		t.Fatalf("failed accept corrupted rejected proposal: %+v", rejected)
	}

	if _, err := st.AcceptProposal(ctx, "p_missing"); err == nil {
		t.Fatal("accepting unknown proposal should fail")
	}
	if err := st.RejectProposal(ctx, "p_missing"); err == nil {
		t.Fatal("rejecting unknown proposal should fail")
	}
	all, err := st.ListProposals(ctx, "")
	if err != nil || len(all) != 2 {
		t.Fatalf("all proposals: %+v err=%v", all, err)
	}
}
