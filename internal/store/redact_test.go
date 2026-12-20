package store

import (
	"context"
	"testing"
	"time"
)

func TestAddEpisodeRedactsSecrets(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	ts := time.Date(2026, 12, 15, 9, 12, 40, 0, time.UTC)
	const awsKey = "AKIAIOSFODNN7EXAMPLE"
	in := Episode{
		Source: "claude-code",
		Role:   "assistant",
		TS:     ts,
		Text:   "deploy with " + awsKey + " password=hunter2pass please",
	}
	out, err := st.AddEpisode(ctx, in)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	wantText := "deploy with [REDACTED:aws-key] password=[REDACTED:secret] please"
	if out.Text != wantText {
		t.Fatalf("returned text = %q, want %q", out.Text, wantText)
	}
	got, err := st.GetEpisode(ctx, out.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Text != wantText {
		t.Fatalf("stored text = %q, want %q", got.Text, wantText)
	}

	// The raw secret must not be searchable.
	hits, _, err := st.Search(ctx, awsKey, 5, time.Time{}, time.Time{}, nil)
	if err != nil {
		t.Fatalf("search raw key: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("raw key matched %d hits: %+v", len(hits), hits)
	}
	hits, _, err = st.Search(ctx, "hunter2pass", 5, time.Time{}, time.Time{}, nil)
	if err != nil {
		t.Fatalf("search raw password: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("raw password matched %d hits", len(hits))
	}
	// Redacted marker text remains searchable.
	hits, _, err = st.Search(ctx, "deploy", 5, time.Time{}, time.Time{}, nil)
	if err != nil {
		t.Fatalf("search deploy: %v", err)
	}
	if len(hits) != 1 || hits[0].Text != wantText {
		t.Fatalf("unexpected redacted hit: %+v", hits)
	}
}

func TestAddEpisodeDedupesOnRedactedText(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	ts := time.Date(2026, 12, 15, 9, 12, 40, 0, time.UTC)
	first, err := st.AddEpisode(ctx, Episode{
		Source: "claude-code",
		Role:   "assistant",
		TS:     ts,
		Text:   "token AKIAIOSFODNN7EXAMPLE stored",
	})
	if err != nil {
		t.Fatalf("add first: %v", err)
	}
	// A different raw secret that redacts to the same text produces the same id.
	second, err := st.AddEpisode(ctx, Episode{
		Source: "claude-code",
		Role:   "assistant",
		TS:     ts,
		Text:   "token AKIAI44QH8DHBEXAMPLE stored",
	})
	if err != nil {
		t.Fatalf("add second: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("expected dedupe on redacted-equal input: %s != %s", first.ID, second.ID)
	}
}
