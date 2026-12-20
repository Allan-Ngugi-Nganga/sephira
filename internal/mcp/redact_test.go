package mcp

import (
	"strings"
	"testing"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func TestGetEpisodeReturnsRedactedText(t *testing.T) {
	srv, st, ctx := openFactsMCPTestStore(t)
	const awsKey = "AKIAIOSFODNN7EXAMPLE"
	ep, err := st.AddEpisode(ctx, store.Episode{
		Source: "claude-code",
		Role:   "assistant",
		TS:     time.Date(2026, 12, 15, 9, 12, 40, 0, time.UTC),
		Text:   "use " + awsKey + " password=hunter2pass",
	})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	out, err := srv.HandleGetEpisode(ctx, GetEpisodeInput{ID: ep.ID})
	if err != nil {
		t.Fatalf("get_episode: %v", err)
	}
	if strings.Contains(out.Text, awsKey) || strings.Contains(out.Text, "hunter2pass") {
		t.Fatalf("get_episode leaked raw secret: %q", out.Text)
	}
	if out.Text != "use [REDACTED:aws-key] password=[REDACTED:secret]" {
		t.Fatalf("unexpected redacted text: %q", out.Text)
	}
}
