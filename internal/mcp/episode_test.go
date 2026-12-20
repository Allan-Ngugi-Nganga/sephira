package mcp

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func requireToolErrorCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("want %s error, got nil", code)
	}
	var te *ToolError
	if !errors.As(err, &te) {
		t.Fatalf("want *ToolError, got %T: %v", err, err)
	}
	if te.Code != code {
		t.Fatalf("want code %s, got %q (%s)", code, te.Code, te.Message)
	}
}

func TestGetEpisodeFullTextAndAudit(t *testing.T) {
	srv, st, ctx := openFactsMCPTestStore(t)
	long := "start " + strings.Repeat("z", 700) + " end"
	ts := time.Date(2026, 12, 15, 9, 12, 40, 0, time.UTC)
	ep, err := st.AddEpisode(ctx, store.Episode{
		Source:         "claude-code",
		Role:           "assistant",
		TS:             ts,
		Text:           long,
		ConversationID: "conv-1",
		Project:        "sephira",
	})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}

	out, err := srv.HandleGetEpisode(ctx, GetEpisodeInput{ID: ep.ID})
	if err != nil {
		t.Fatalf("get_episode: %v", err)
	}
	if out.Text != long || len([]rune(out.Text)) <= 500 {
		t.Fatalf("full text not returned: got %d runes", len([]rune(out.Text)))
	}
	if out.ID != ep.ID || out.Source != "claude-code" || out.Role != "assistant" ||
		out.TS != "2026-12-15T09:12:40Z" || out.ConversationID != "conv-1" || out.Project != "sephira" {
		t.Fatalf("unexpected episode output: %+v", out)
	}

	rows, err := st.ListAudit(ctx, 0)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("audit rows = %d, want 1", len(rows))
	}
	row := rows[0]
	if row.Actor != "stdio" || row.Action != "read" || row.ResultCount != 1 ||
		len(row.ResultIDs) != 1 || row.ResultIDs[0] != ep.ID {
		t.Fatalf("unexpected audit row: %+v", row)
	}
}

func TestGetEpisodeIncludesCommits(t *testing.T) {
	srv, st, ctx := openFactsMCPTestStore(t)
	ep, err := st.AddEpisode(ctx, store.Episode{
		Source: "test",
		Role:   "user",
		TS:     time.Date(2026, 12, 15, 9, 12, 40, 0, time.UTC),
		Text:   "episode with commits",
	})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}

	out, err := srv.HandleGetEpisode(ctx, GetEpisodeInput{ID: ep.ID})
	if err != nil {
		t.Fatalf("get_episode: %v", err)
	}
	if out.Commits == nil || len(out.Commits) != 0 {
		t.Fatalf("commits = %#v, want empty non-nil slice", out.Commits)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal output: %v", err)
	}
	if !strings.Contains(string(raw), `"commits":[]`) {
		t.Fatalf("empty commits must encode as [], got %s", raw)
	}

	c := store.Commit{
		Hash:    "abc123",
		Repo:    "/tmp/repo",
		TS:      "2026-12-15T09:13:00Z",
		Subject: "feat: linked commit",
	}
	if err := st.LinkCommit(ctx, ep.ID, c); err != nil {
		t.Fatalf("link commit: %v", err)
	}
	out, err = srv.HandleGetEpisode(ctx, GetEpisodeInput{ID: ep.ID})
	if err != nil {
		t.Fatalf("get_episode with commits: %v", err)
	}
	if len(out.Commits) != 1 || out.Commits[0] != c {
		t.Fatalf("commits = %+v, want [%+v]", out.Commits, c)
	}
}

func TestGetEpisodeInvalidInput(t *testing.T) {
	srv, st, ctx := openFactsMCPTestStore(t)
	for _, in := range []GetEpisodeInput{{ID: ""}, {ID: "   "}} {
		_, err := srv.HandleGetEpisode(ctx, in)
		requireToolErrorCode(t, err, "invalid_input")
	}
	rows, err := st.ListAudit(ctx, 0)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("audit rows = %d, want 2 (one per call)", len(rows))
	}
	for _, r := range rows {
		if r.Action != "read" || r.ResultCount != 0 || r.ResultIDs == nil || len(r.ResultIDs) != 0 {
			t.Fatalf("unexpected audit row for invalid call: %+v", r)
		}
	}
}

func TestGetEpisodeNotFound(t *testing.T) {
	srv, st, ctx := openFactsMCPTestStore(t)
	_, err := srv.HandleGetEpisode(ctx, GetEpisodeInput{ID: "e_missing"})
	requireToolErrorCode(t, err, "not_found")

	rows, err := st.ListAudit(ctx, 0)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("audit rows = %d, want 1", len(rows))
	}
	row := rows[0]
	if row.Actor != "stdio" || row.Action != "read" || row.ResultCount != 0 ||
		row.ResultIDs == nil || len(row.ResultIDs) != 0 {
		t.Fatalf("unexpected audit row for not_found: %+v", row)
	}

	// The MCP handler surfaces the protocol error code as a tool error.
	res, _, herr := srv.handleGetEpisode(ctx, nil, GetEpisodeInput{ID: "e_missing"})
	if herr != nil {
		t.Fatalf("mcp handler returned protocol error: %v", herr)
	}
	if res == nil || !res.IsError || len(res.Content) != 1 {
		t.Fatalf("want MCP tool error result, got %+v", res)
	}
	tc, ok := res.Content[0].(*sdkmcp.TextContent)
	if !ok {
		t.Fatalf("want text content, got %T", res.Content[0])
	}
	var te ToolError
	if err := json.Unmarshal([]byte(tc.Text), &te); err != nil {
		t.Fatalf("decode tool error: %v", err)
	}
	if te.Code != "not_found" {
		t.Fatalf("tool error code = %q, want not_found", te.Code)
	}
}
