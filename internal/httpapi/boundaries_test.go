package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func TestBundleIncludesBoundaries(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	ep, err := e.st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", TS: e.now, Scope: "work", Text: strings.Repeat("work ", 60)})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	if _, err := e.st.AddFact(ctx, store.Fact{Claim: "An active fact about work.", Scope: "work", SourceEpisodeID: ep.ID}); err != nil {
		t.Fatalf("add fact: %v", err)
	}
	for _, b := range []store.Boundary{
		{Rule: "Never mention my salary.", CreatedAt: "2026-12-01T00:00:00Z"},
		{Rule: "Never mention the client's name.", Scope: "work", CreatedAt: "2026-12-01T00:00:01Z"},
		{Rule: "Never mention the side project.", Scope: "projects", CreatedAt: "2026-12-01T00:00:02Z"},
	} {
		if _, err := e.st.AddBoundary(ctx, b); err != nil {
			t.Fatalf("add boundary: %v", err)
		}
	}
	access, _, _ := e.mint("read:work", "Cursor")

	code, _, body := e.get("/bundle?scope=work", access)
	if code != 200 {
		t.Fatalf("bundle: %d %s", code, body)
	}
	var b bundleResponse
	if err := json.Unmarshal(body, &b); err != nil {
		t.Fatalf("bundle json: %v", err)
	}
	if got := strings.Join(b.Boundaries, "|"); got != "Never mention my salary.|Never mention the client's name." {
		t.Fatalf("boundaries = %q", got)
	}

	// Boundaries survive a budget that trims everything else.
	code, _, body = e.get("/bundle?scope=work&max_tokens=1", access)
	if code != 200 {
		t.Fatalf("tiny bundle: %d %s", code, body)
	}
	b = bundleResponse{}
	if err := json.Unmarshal(body, &b); err != nil {
		t.Fatalf("bundle json: %v", err)
	}
	if len(b.Facts) != 0 || len(b.Episodes) != 0 {
		t.Fatalf("expected trimmed facts/episodes, got %+v", b)
	}
	if len(b.Boundaries) != 2 {
		t.Fatalf("boundaries lost under tight budget: %v", b.Boundaries)
	}
	if b.Note != "trimmed to fit the token budget" {
		t.Fatalf("note = %q", b.Note)
	}

	// A scope the token lacks is forbidden and leaks no boundary text.
	code, _, body = e.get("/bundle?scope=projects", access)
	if code != 403 || strings.Contains(string(body), "side project") {
		t.Fatalf("projects bundle: %d %s", code, body)
	}
}
