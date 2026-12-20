package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestDeniedCallsAreAudited(t *testing.T) {
	srv, st, ctx := openFactsMCPTestStore(t)
	work, projects := seedScopedEpisodes(t, st, ctx)
	t.Setenv("SEPHIRA_SCOPES", "work")

	_, err := srv.HandleSearch(ctx, SearchInput{Query: "shared", Scopes: []string{"projects"}})
	requireToolErrorCode(t, err, "scope_denied")
	_, err = srv.HandleGetContext(ctx, GetContextInput{Scope: "projects"})
	requireToolErrorCode(t, err, "scope_denied")
	_, err = srv.HandleGetEpisode(ctx, GetEpisodeInput{ID: projects.ID})
	requireToolErrorCode(t, err, "scope_denied")
	_, err = srv.HandleRemember(ctx, RememberInput{Claim: "Prefers tabs for indentation.", Scope: "work", SourceEpisodeID: work.ID})
	requireToolErrorCode(t, err, "scope_denied")

	rows, err := st.ListAudit(ctx, 0)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("audit rows = %d, want 4 (%+v)", len(rows), rows)
	}
	byAction := map[string]int{}
	qsum := sha256.Sum256([]byte("shared"))
	wantHash := hex.EncodeToString(qsum[:])
	for _, r := range rows {
		byAction[r.Action]++
		if r.ResultCount != 0 || len(r.ResultIDs) != 0 || r.ResultIDs == nil {
			t.Fatalf("denied audit row leaks results: %+v", r)
		}
		if r.Action == "search_denied" && r.QueryHash != wantHash {
			t.Fatalf("search_denied query hash = %q, want %q", r.QueryHash, wantHash)
		}
		if r.Action == "search_denied" && r.Scope != "projects" {
			t.Fatalf("search_denied scope = %q, want projects", r.Scope)
		}
	}
	for _, action := range []string{"search_denied", "read_denied", "propose_denied"} {
		want := 1
		if action == "read_denied" {
			want = 2
		}
		if byAction[action] != want {
			t.Fatalf("action %s count = %d, want %d (all: %v)", action, byAction[action], want, byAction)
		}
	}
}

func TestRememberChecksTargetAndSourceScope(t *testing.T) {
	srv, st, ctx := openFactsMCPTestStore(t)
	work, projects := seedScopedEpisodes(t, st, ctx)
	t.Setenv("SEPHIRA_SCOPES", "work,propose")

	// Target scope not granted.
	_, err := srv.HandleRemember(ctx, RememberInput{
		Claim: "Prefers tabs for indentation.", Scope: "projects", SourceEpisodeID: work.ID,
	})
	requireToolErrorCode(t, err, "scope_denied")

	// Source episode outside the granted read scopes.
	_, err = srv.HandleRemember(ctx, RememberInput{
		Claim: "Prefers tabs for indentation.", Scope: "work", SourceEpisodeID: projects.ID,
	})
	requireToolErrorCode(t, err, "scope_denied")

	// Nothing was created and both refusals were audited.
	props, err := st.ListProposals(ctx, "")
	if err != nil || len(props) != 0 {
		t.Fatalf("denied remember created proposals: %+v err=%v", props, err)
	}
	rows, err := st.ListAudit(ctx, 0)
	if err != nil || len(rows) != 2 {
		t.Fatalf("audit rows = %+v err=%v", rows, err)
	}
	for _, r := range rows {
		if r.Action != "propose_denied" || r.ResultCount != 0 {
			t.Fatalf("unexpected audit row: %+v", r)
		}
	}

	// Granted scope and source: succeeds.
	out, err := srv.HandleRemember(ctx, RememberInput{
		Claim: "Prefers tabs for indentation.", Scope: "work", SourceEpisodeID: work.ID,
	})
	if err != nil {
		t.Fatalf("granted remember: %v", err)
	}
	if out.Status != "pending" {
		t.Fatalf("status = %q, want pending", out.Status)
	}
}
