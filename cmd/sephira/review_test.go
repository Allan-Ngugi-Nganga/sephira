package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func seedReviewStore(t *testing.T, ctx context.Context, path string) (string, string) {
	t.Helper()
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ep, err := st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", Text: "review episode"})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	p1, err := st.AddProposal(ctx, store.Proposal{Claim: "First pending claim.", Scope: "work", SourceEpisodeID: ep.ID})
	if err != nil {
		t.Fatalf("add proposal 1: %v", err)
	}
	p2, err := st.AddProposal(ctx, store.Proposal{Claim: "Second pending claim.", Scope: "work", SourceEpisodeID: ep.ID})
	if err != nil {
		t.Fatalf("add proposal 2: %v", err)
	}
	return p1.ID, p2.ID
}

func TestReviewListAcceptReject(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "review.db")
	p1, p2 := seedReviewStore(t, ctx, path)

	var out bytes.Buffer
	if err := runReview(ctx, []string{"-db", path}, &out); err != nil {
		t.Fatalf("review list: %v", err)
	}
	if !strings.Contains(out.String(), p1) || !strings.Contains(out.String(), p2) {
		t.Fatalf("pending list missing proposals: %q", out.String())
	}
	if !strings.Contains(out.String(), "First pending claim.") {
		t.Fatalf("pending list missing claim: %q", out.String())
	}

	out.Reset()
	if err := runReview(ctx, []string{"-db", path, "accept", p1}, &out); err != nil {
		t.Fatalf("review accept: %v", err)
	}
	if !strings.Contains(out.String(), "accepted") || !strings.Contains(out.String(), p1) {
		t.Fatalf("accept output: %q", out.String())
	}
	out.Reset()
	if err := runReview(ctx, []string{"-db", path, "reject", p2}, &out); err != nil {
		t.Fatalf("review reject: %v", err)
	}
	if !strings.Contains(out.String(), "rejected") || !strings.Contains(out.String(), p2) {
		t.Fatalf("reject output: %q", out.String())
	}

	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer st.Close()
	facts, err := st.ListFacts(ctx, "work", 0)
	if err != nil || len(facts) != 1 || facts[0].Claim != "First pending claim." {
		t.Fatalf("facts after review: %+v err=%v", facts, err)
	}
	pending, err := st.ListProposals(ctx, store.ProposalPending)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending after review: %+v err=%v", pending, err)
	}

	// Empty pending list is a normal, non-error outcome.
	out.Reset()
	if err := runReview(ctx, []string{"-db", path}, &out); err != nil {
		t.Fatalf("review empty list: %v", err)
	}
	if !strings.Contains(out.String(), "no pending") {
		t.Fatalf("empty list output: %q", out.String())
	}

	// Re-accepting an accepted proposal is an error.
	if err := runReview(ctx, []string{"-db", path, "accept", p1}, &out); err == nil {
		t.Fatal("re-accepting should fail")
	}
	if err := runReview(ctx, []string{"-db", path, "bogus", p1}, &out); err == nil {
		t.Fatal("unknown action should fail")
	}
	if err := runReview(ctx, []string{"-db", path, "accept"}, &out); err == nil {
		t.Fatal("missing id should fail")
	}
}
