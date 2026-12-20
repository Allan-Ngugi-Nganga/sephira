package mcp

import (
	"errors"
	"strings"
	"testing"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func TestRememberEvidenceQuoteAndKey(t *testing.T) {
	srv, st, ctx := openFactsMCPTestStore(t)
	ep, err := st.AddEpisode(ctx, store.Episode{
		Source: "test", Role: "user",
		Text: "I prefer Go over Python for backend services.",
	})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}

	// A quote that is not in the source episode text is rejected.
	_, err = srv.HandleRemember(ctx, RememberInput{
		Claim: "Prefers Go for backend services.", Scope: "preferences",
		SourceEpisodeID: ep.ID, EvidenceQuote: "prefer Rust over Go",
	})
	requireInvalidInput(t, err)

	// A key longer than 64 runes is rejected.
	_, err = srv.HandleRemember(ctx, RememberInput{
		Claim: "Prefers Go for backend services.", Scope: "preferences",
		SourceEpisodeID: ep.ID, Key: strings.Repeat("k", 65),
	})
	requireInvalidInput(t, err)

	if props, _ := st.ListProposals(ctx, ""); len(props) != 0 {
		t.Fatalf("invalid remember created proposals: %+v", props)
	}

	// A valid quote and a 64-rune key are stored on the proposal.
	key := strings.Repeat("k", 64)
	out, err := srv.HandleRemember(ctx, RememberInput{
		Claim: "Prefers Go for backend services.", Scope: "preferences",
		SourceEpisodeID: ep.ID, Key: "  " + key + "  ",
		EvidenceQuote: "prefer Go over Python", ExpectedRevision: 3,
	})
	if err != nil {
		t.Fatalf("remember with quote: %v", err)
	}
	props, err := st.ListProposals(ctx, store.ProposalPending)
	if err != nil || len(props) != 1 || props[0].ID != out.ProposalID {
		t.Fatalf("pending proposal: %+v err=%v", props, err)
	}
	p := props[0]
	if p.Key != key || p.EvidenceQuote != "prefer Go over Python" || p.ExpectedRevision != 3 {
		t.Fatalf("proposal did not store key/quote/expected_revision: %+v", p)
	}
}

func TestRememberKeyedConflict(t *testing.T) {
	srv, st, ctx := openFactsMCPTestStore(t)
	ep, err := st.AddEpisode(ctx, store.Episode{
		Source: "test", Role: "user",
		Text: "I use Go for backend services.",
	})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	fact, err := st.AddFact(ctx, store.Fact{
		Claim: "Uses Go for backend services.", Scope: "work",
		SourceEpisodeID: ep.ID, Key: "backend_language",
	})
	if err != nil {
		t.Fatalf("add keyed fact: %v", err)
	}

	// expected_revision 0 means "I thought there was none": conflict.
	_, err = srv.HandleRemember(ctx, RememberInput{
		Claim: "Uses Rust for backend services.", Scope: "work",
		SourceEpisodeID: ep.ID, Key: "backend_language", ExpectedRevision: 0,
	})
	if err == nil {
		t.Fatal("want conflict error, got nil")
	}
	var te *ToolError
	if !errors.As(err, &te) {
		t.Fatalf("want *ToolError, got %T: %v", err, err)
	}
	if te.Code != "conflict" {
		t.Fatalf("want code conflict, got %q (%s)", te.Code, te.Message)
	}
	for _, want := range []string{fact.ID, "revision 1", fact.Claim, "expected_revision 1"} {
		if !strings.Contains(te.Message, want) {
			t.Fatalf("conflict message %q missing %q", te.Message, want)
		}
	}
	// The tool result path renders the conflict as an MCP error payload.
	res, _, herr := srv.handleRemember(ctx, nil, RememberInput{
		Claim: "Uses Rust for backend services.", Scope: "work",
		SourceEpisodeID: ep.ID, Key: "backend_language", ExpectedRevision: 0,
	})
	if herr != nil || res == nil || !res.IsError || len(res.Content) == 0 {
		t.Fatalf("handleRemember conflict result: res=%+v err=%v", res, herr)
	}
	if props, _ := st.ListProposals(ctx, ""); len(props) != 0 {
		t.Fatalf("conflict created proposals: %+v", props)
	}
	if facts, _ := st.ListFacts(ctx, "work", 0); len(facts) != 1 || facts[0].ID != fact.ID {
		t.Fatalf("conflict changed facts: %+v", facts)
	}

	// Retrying with the current revision is accepted.
	out, err := srv.HandleRemember(ctx, RememberInput{
		Claim: "Uses Rust for backend services.", Scope: "work",
		SourceEpisodeID: ep.ID, Key: "backend_language", ExpectedRevision: 1,
	})
	if err != nil {
		t.Fatalf("remember with current revision: %v", err)
	}
	props, _ := st.ListProposals(ctx, store.ProposalPending)
	if len(props) != 1 || props[0].ID != out.ProposalID ||
		props[0].Key != "backend_language" || props[0].ExpectedRevision != 1 {
		t.Fatalf("proposal after retry: %+v", props)
	}
	next, err := st.AcceptProposal(ctx, out.ProposalID)
	if err != nil {
		t.Fatalf("accept retried proposal: %v", err)
	}
	if next.Rev != 2 || next.Key != "backend_language" {
		t.Fatalf("superseding fact: %+v", next)
	}
	// A second conflict now names revision 2.
	_, err = srv.HandleRemember(ctx, RememberInput{
		Claim: "Uses C for backend services.", Scope: "work",
		SourceEpisodeID: ep.ID, Key: "backend_language", ExpectedRevision: 1,
	})
	if !errors.As(err, &te) || te.Code != "conflict" || !strings.Contains(te.Message, "revision 2") ||
		!strings.Contains(te.Message, next.ID) {
		t.Fatalf("second conflict: %v", err)
	}
}

func TestGetContextHidesStaleAndCounts(t *testing.T) {
	srv, st, ctx := openFactsMCPTestStore(t)
	ep, err := st.AddEpisode(ctx, store.Episode{
		Source: "test", Role: "user",
		Text: "I prefer Go over Python for backend services.",
	})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	valid, err := st.AddFact(ctx, store.Fact{
		Claim: "Prefers Go for backend services.", Scope: "preferences",
		SourceEpisodeID: ep.ID, ValidFrom: "2026-01-01",
		Key: "backend_language", EvidenceQuote: "prefer Go over Python",
	})
	if err != nil {
		t.Fatalf("add valid fact: %v", err)
	}
	if _, err := st.AddFact(ctx, store.Fact{
		Claim: "Prefers Rust for backend services.", Scope: "preferences",
		SourceEpisodeID: ep.ID, ValidFrom: "2026-02-01",
		EvidenceQuote: "prefer Rust",
	}); err != nil {
		t.Fatalf("add stale fact: %v", err)
	}
	if _, err := st.AddFact(ctx, store.Fact{
		Claim: "Mentions a deleted episode.", Scope: "preferences",
		SourceEpisodeID: "e_missing", ValidFrom: "2026-03-01",
	}); err != nil {
		t.Fatalf("add unverifiable fact: %v", err)
	}

	out, err := srv.HandleGetContext(ctx, GetContextInput{Scope: "preferences"})
	if err != nil {
		t.Fatalf("get_context: %v", err)
	}
	if len(out.Facts) != 1 || out.Facts[0].ID != valid.ID {
		t.Fatalf("want only the valid fact, got %+v", out.Facts)
	}
	cf := out.Facts[0]
	if cf.Key != "backend_language" || cf.Revision != 1 || cf.Validity != store.ValidityValid {
		t.Fatalf("ContextFact missing key/revision/validity: %+v", cf)
	}
	if out.StaleHidden != 2 {
		t.Fatalf("stale_hidden = %d, want 2", out.StaleHidden)
	}
	if out.Note == "" || !strings.Contains(out.Note, "2") {
		t.Fatalf("note should mention 2 hidden facts: %q", out.Note)
	}
	if !strings.Contains(strings.ToLower(out.Note), "stale") {
		t.Fatalf("note should explain hidden facts are stale/unverifiable: %q", out.Note)
	}

	// When every active fact is hidden, facts is empty, no error, note explains.
	if _, err := st.AddFact(ctx, store.Fact{
		Claim: "Only stale claim here.", Scope: "voice",
		SourceEpisodeID: ep.ID, EvidenceQuote: "not in the text",
	}); err != nil {
		t.Fatalf("add voice stale fact: %v", err)
	}
	voice, err := srv.HandleGetContext(ctx, GetContextInput{Scope: "voice"})
	if err != nil {
		t.Fatalf("get_context all hidden: %v", err)
	}
	if voice.Facts == nil || len(voice.Facts) != 0 || voice.StaleHidden != 1 || voice.Note == "" {
		t.Fatalf("all-hidden response: %+v", voice)
	}
}
