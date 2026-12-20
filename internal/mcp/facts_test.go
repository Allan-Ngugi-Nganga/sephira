package mcp

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func openFactsMCPTestStore(t *testing.T) (*Server, *store.Store, context.Context) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "mcp-facts.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return &Server{store: st}, st, ctx
}

func seedFactsMCPEpisode(t *testing.T, st *store.Store, ctx context.Context) store.Episode {
	t.Helper()
	ep, err := st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", Text: "source episode"})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	return ep
}

func requireInvalidInput(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("want invalid_input error, got nil")
	}
	var te *ToolError
	if !errors.As(err, &te) {
		t.Fatalf("want *ToolError, got %T: %v", err, err)
	}
	if te.Code != "invalid_input" {
		t.Fatalf("want code invalid_input, got %q (%s)", te.Code, te.Message)
	}
}

func TestGetContextBudgetAndEmptyNote(t *testing.T) {
	srv, st, ctx := openFactsMCPTestStore(t)
	ep := seedFactsMCPEpisode(t, st, ctx)

	older, err := st.AddFact(ctx, store.Fact{
		Claim: strings.Repeat("a", 20), Scope: "work",
		SourceEpisodeID: ep.ID, ValidFrom: "2026-01-01",
	})
	if err != nil {
		t.Fatalf("add older fact: %v", err)
	}
	newer, err := st.AddFact(ctx, store.Fact{
		Claim: strings.Repeat("b", 20), Scope: "work",
		SourceEpisodeID: ep.ID, ValidFrom: "2026-03-01",
	})
	if err != nil {
		t.Fatalf("add newer fact: %v", err)
	}
	// Superseded facts never appear.
	if _, err := st.AddFact(ctx, store.Fact{
		Claim: strings.Repeat("c", 20), Scope: "work",
		SourceEpisodeID: ep.ID, ValidFrom: "2026-04-01", Status: store.FactSuperseded,
	}); err != nil {
		t.Fatalf("add superseded fact: %v", err)
	}

	// Default budget (300 tokens = 1200 chars) returns both active facts,
	// newest first, and as_of is RFC3339.
	out, err := srv.HandleGetContext(ctx, GetContextInput{Scope: "work"})
	if err != nil {
		t.Fatalf("get_context default budget: %v", err)
	}
	if len(out.Facts) != 2 || out.Facts[0].ID != newer.ID || out.Facts[1].ID != older.ID {
		t.Fatalf("unexpected facts: %+v", out.Facts)
	}
	if _, err := time.Parse(time.RFC3339, out.AsOf); err != nil {
		t.Fatalf("as_of not RFC3339: %q", out.AsOf)
	}
	if out.Note != "" {
		t.Fatalf("want empty note when facts fit, got %q", out.Note)
	}

	// Budget 5 tokens = 20 chars: only the newest fact fits, older is trimmed.
	out, err = srv.HandleGetContext(ctx, GetContextInput{Scope: "work", BudgetTokens: 5})
	if err != nil {
		t.Fatalf("get_context tight budget: %v", err)
	}
	if len(out.Facts) != 1 || out.Facts[0].ID != newer.ID {
		t.Fatalf("budget trim: want only newest, got %+v", out.Facts)
	}

	// Budget 4 tokens = 16 chars: nothing fits, facts empty with a note, no error.
	out, err = srv.HandleGetContext(ctx, GetContextInput{Scope: "work", BudgetTokens: 4})
	if err != nil {
		t.Fatalf("get_context too-small budget: %v", err)
	}
	if out.Facts == nil || len(out.Facts) != 0 {
		t.Fatalf("want non-nil empty facts, got %#v", out.Facts)
	}
	if out.Note == "" {
		t.Fatal("want a note when nothing fits")
	}

	// Budget above the maximum is clamped and still succeeds.
	out, err = srv.HandleGetContext(ctx, GetContextInput{Scope: "work", BudgetTokens: 999999})
	if err != nil || len(out.Facts) != 2 {
		t.Fatalf("oversized budget: %+v err=%v", out.Facts, err)
	}

	// Empty scope result: facts [], non-empty note, no error.
	out, err = srv.HandleGetContext(ctx, GetContextInput{Scope: "voice"})
	if err != nil {
		t.Fatalf("get_context empty scope: %v", err)
	}
	if out.Facts == nil || len(out.Facts) != 0 || out.Note == "" {
		t.Fatalf("empty scope response: %+v", out)
	}

	// Scope is required and must be one of the five.
	_, err = srv.HandleGetContext(ctx, GetContextInput{})
	requireInvalidInput(t, err)
	_, err = srv.HandleGetContext(ctx, GetContextInput{Scope: "bogus"})
	requireInvalidInput(t, err)

	// Every read is audited, including the empty ones.
	rows, err := st.ListAudit(ctx, 0)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	readRows := 0
	for _, r := range rows {
		if r.Action == "read" {
			readRows++
		}
	}
	if readRows != 5 {
		t.Fatalf("want 5 audited reads (4 work + 1 voice), got %d: %+v", readRows, rows)
	}
	if rows[len(rows)-1].Scope != "work" || len(rows[len(rows)-1].ResultIDs) != 2 {
		t.Fatalf("first audit row mismatch: %+v", rows[len(rows)-1])
	}
	if rows[0].Scope != "voice" || len(rows[0].ResultIDs) != 0 {
		t.Fatalf("latest audit row mismatch: %+v", rows[0])
	}
}

func TestRememberValidationAndAudit(t *testing.T) {
	srv, st, ctx := openFactsMCPTestStore(t)
	ep := seedFactsMCPEpisode(t, st, ctx)

	bad := []RememberInput{
		{Claim: "short", Scope: "preferences", SourceEpisodeID: ep.ID},
		{Claim: strings.Repeat("x", 301), Scope: "preferences", SourceEpisodeID: ep.ID},
		{Claim: "Valid length claim.", Scope: "bogus", SourceEpisodeID: ep.ID},
		{Claim: "Valid length claim.", Scope: "preferences", SourceEpisodeID: "e_missing"},
		{Claim: "Valid length claim.", Scope: "preferences", SourceEpisodeID: ""},
	}
	for _, in := range bad {
		_, err := srv.HandleRemember(ctx, in)
		requireInvalidInput(t, err)
	}
	props, err := st.ListProposals(ctx, "")
	if err != nil || len(props) != 0 {
		t.Fatalf("invalid remember created proposals: %+v err=%v", props, err)
	}
	rows, _ := st.ListAudit(ctx, 0)
	for _, r := range rows {
		if r.Action == "propose" {
			t.Fatalf("failed remember wrote a propose audit row: %+v", r)
		}
	}

	boundary := []string{"123456", strings.Repeat("z", 300)}
	for _, claim := range boundary {
		out, err := srv.HandleRemember(ctx, RememberInput{Claim: claim, Scope: "preferences", SourceEpisodeID: ep.ID})
		if err != nil {
			t.Fatalf("remember boundary claim len %d: %v", len(claim), err)
		}
		if !strings.HasPrefix(out.ProposalID, "p_") || out.Status != "pending" {
			t.Fatalf("unexpected remember output: %+v", out)
		}
	}

	out, err := srv.HandleRemember(ctx, RememberInput{
		Claim: "Prefers Go for backend services.", Scope: "preferences", SourceEpisodeID: ep.ID,
	})
	if err != nil {
		t.Fatalf("remember: %v", err)
	}
	if !strings.HasPrefix(out.ProposalID, "p_") || out.Status != "pending" {
		t.Fatalf("unexpected remember output: %+v", out)
	}
	pending, err := st.ListProposals(ctx, store.ProposalPending)
	if err != nil || len(pending) != 3 {
		t.Fatalf("pending proposals: %+v err=%v", pending, err)
	}
	// Remember never writes a fact directly.
	if facts, err := st.ListFacts(ctx, "", 0); err != nil || len(facts) != 0 {
		t.Fatalf("remember wrote facts: %+v err=%v", facts, err)
	}
	found := false
	for _, p := range pending {
		if p.ID == out.ProposalID && p.Claim == "Prefers Go for backend services." {
			found = true
			created, cerr := time.Parse(time.RFC3339, p.CreatedAt)
			expires, eerr := time.Parse(time.RFC3339, p.ExpiresAt)
			if cerr != nil || eerr != nil {
				t.Fatalf("proposal timestamps: %q %q", p.CreatedAt, p.ExpiresAt)
			}
			if expires.Sub(created) != 7*24*time.Hour {
				t.Fatalf("proposal should expire in 7 days, got %s", expires.Sub(created))
			}
		}
	}
	if !found {
		t.Fatalf("proposal %s not listed: %+v", out.ProposalID, pending)
	}
	rows, err = st.ListAudit(ctx, 0)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	proposeRows := 0
	for _, r := range rows {
		if r.Action == "propose" {
			proposeRows++
			if len(r.ResultIDs) != 1 || !strings.HasPrefix(r.ResultIDs[0], "p_") {
				t.Fatalf("propose audit result ids: %+v", r)
			}
		}
	}
	if proposeRows != 3 {
		t.Fatalf("want 3 propose audit rows, got %d", proposeRows)
	}
	if rows[0].Action != "propose" || rows[0].ResultIDs[0] != out.ProposalID {
		t.Fatalf("latest audit row: %+v", rows[0])
	}
}
