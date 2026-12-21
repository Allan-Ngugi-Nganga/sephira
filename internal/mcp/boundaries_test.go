package mcp

import (
	"strings"
	"testing"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func TestBoundariesInGetContextAndSearch(t *testing.T) {
	srv, st, ctx := openFactsMCPTestStore(t)
	_, _ = seedScopedEpisodes(t, st, ctx)
	t.Setenv("SEPHIRA_SCOPES", "work,projects")

	global, err := st.AddBoundary(ctx, store.Boundary{Rule: "Never mention my salary.", CreatedAt: "2026-12-01T00:00:00Z"})
	if err != nil {
		t.Fatalf("add global boundary: %v", err)
	}
	workB, err := st.AddBoundary(ctx, store.Boundary{Rule: "Never mention the client's name.", Scope: "work", CreatedAt: "2026-12-01T00:00:01Z"})
	if err != nil {
		t.Fatalf("add work boundary: %v", err)
	}
	projB, err := st.AddBoundary(ctx, store.Boundary{Rule: "Never mention the side project.", Scope: "projects", CreatedAt: "2026-12-01T00:00:02Z"})
	if err != nil {
		t.Fatalf("add projects boundary: %v", err)
	}

	// get_context for work returns the global + work rules, never projects.
	out, err := srv.HandleGetContext(ctx, GetContextInput{Scope: "work"})
	if err != nil {
		t.Fatalf("get_context work: %v", err)
	}
	if got := strings.Join(out.Boundaries, "|"); got != global.Rule+"|"+workB.Rule {
		t.Fatalf("work boundaries = %q", got)
	}
	if len(out.Facts) != 0 {
		t.Fatalf("expected no facts in fixture, got %d", len(out.Facts))
	}

	out, err = srv.HandleGetContext(ctx, GetContextInput{Scope: "projects"})
	if err != nil {
		t.Fatalf("get_context projects: %v", err)
	}
	if got := strings.Join(out.Boundaries, "|"); got != global.Rule+"|"+projB.Rule {
		t.Fatalf("projects boundaries = %q", got)
	}

	// A boundary is never a search hit.
	res, err := srv.HandleSearch(ctx, SearchInput{Query: "salary"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Matches) != 0 {
		t.Fatalf("boundary text leaked into search: %+v", res.Matches)
	}
	res, err = srv.HandleSearch(ctx, SearchInput{Query: "client"})
	if err != nil {
		t.Fatalf("search client: %v", err)
	}
	for _, m := range res.Matches {
		if strings.Contains(m.Text, "Never mention") {
			t.Fatalf("boundary text as a match: %+v", m)
		}
	}

	// Removing a boundary takes effect on the next call.
	if ok, err := st.RevokeBoundary(ctx, workB.ID); err != nil || !ok {
		t.Fatalf("revoke boundary: %v %v", ok, err)
	}
	out, err = srv.HandleGetContext(ctx, GetContextInput{Scope: "work"})
	if err != nil {
		t.Fatalf("get_context after revoke: %v", err)
	}
	if got := strings.Join(out.Boundaries, "|"); got != global.Rule {
		t.Fatalf("boundaries after revoke = %q", got)
	}

	// A scope outside the grant is denied and leaks no boundaries.
	t.Setenv("SEPHIRA_SCOPES", "work")
	out, err = srv.HandleGetContext(ctx, GetContextInput{Scope: "projects"})
	requireToolErrorCode(t, err, "scope_denied")
	if len(out.Boundaries) != 0 {
		t.Fatalf("denied scope returned boundaries: %v", out.Boundaries)
	}
}

func TestBoundariesWorkWithoutFacts(t *testing.T) {
	srv, st, ctx := openFactsMCPTestStore(t)
	t.Setenv("SEPHIRA_SCOPES", "preferences")
	if _, err := st.AddBoundary(ctx, store.Boundary{Rule: "Never discuss my location."}); err != nil {
		t.Fatalf("add boundary: %v", err)
	}
	out, err := srv.HandleGetContext(ctx, GetContextInput{Scope: "preferences"})
	if err != nil {
		t.Fatalf("get_context: %v", err)
	}
	if len(out.Boundaries) != 1 || out.Boundaries[0] != "Never discuss my location." {
		t.Fatalf("boundaries = %v", out.Boundaries)
	}
	if out.Note == "" {
		t.Fatalf("expected the empty-facts note to stay")
	}
}
