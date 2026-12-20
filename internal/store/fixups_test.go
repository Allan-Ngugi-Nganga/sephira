package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/redact"
)

const testAWSKey = "AKIAIOSFODNN7EXAMPLE"

func TestAddEpisodeScopeRetag(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "retag.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	ts := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	base := Episode{ID: "e_tag", Source: "test", Role: "user", TS: ts, Text: "scope retag content"}

	got, err := st.AddEpisode(ctx, base)
	if err != nil {
		t.Fatalf("add default: %v", err)
	}
	if got.Scope != "work" {
		t.Fatalf("default scope = %q, want work", got.Scope)
	}

	reTag := base
	reTag.Scope = "projects"
	got, err = st.AddEpisode(ctx, reTag)
	if err != nil {
		t.Fatalf("retag: %v", err)
	}
	if got.Scope != "projects" {
		t.Fatalf("explicit retag scope = %q, want projects", got.Scope)
	}
	stored, err := st.GetEpisode(ctx, "e_tag")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if stored.Scope != "projects" {
		t.Fatalf("stored scope after retag = %q, want projects", stored.Scope)
	}

	// An unspecified scope keeps whatever the episode already has.
	got, err = st.AddEpisode(ctx, base)
	if err != nil {
		t.Fatalf("re-add default: %v", err)
	}
	if got.Scope != "projects" {
		t.Fatalf("unspecified re-add scope = %q, want projects kept", got.Scope)
	}
	stored, err = st.GetEpisode(ctx, "e_tag")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if stored.Scope != "projects" {
		t.Fatalf("stored scope after unspecified re-add = %q, want projects", stored.Scope)
	}

	tagged := base
	tagged.Scope = "identity"
	if _, err := st.AddEpisode(ctx, tagged); err != nil {
		t.Fatalf("retag identity: %v", err)
	}
	stored, err = st.GetEpisode(ctx, "e_tag")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if stored.Scope != "identity" {
		t.Fatalf("stored scope = %q, want identity", stored.Scope)
	}
}

func TestScrubRewritesOldRows(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "scrub.db")
	st, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	raw := "deploy with key " + testAWSKey + " and password=superSecret99"
	if _, err := st.db.ExecContext(ctx,
		`INSERT INTO episodes(id, source, role, ts, text, conversation_id, project, scope)
		 VALUES ('e_raw', 'test', 'user', ?, ?, '', '', 'work')`,
		formatTS(time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)), raw); err != nil {
		t.Fatalf("insert raw episode: %v", err)
	}
	if _, err := st.db.ExecContext(ctx,
		`INSERT INTO facts(id, claim, scope, source_episode_id, valid_from, superseded_by, status, key, rev, evidence_quote)
		 VALUES ('f_raw', ?, 'work', 'e_raw', '2026-12-19', '', 'active', '', 1, '')`,
		"token is "+testAWSKey); err != nil {
		t.Fatalf("insert raw fact: %v", err)
	}
	if _, err := st.db.ExecContext(ctx,
		`INSERT INTO fact_revisions(fact_id, claim, scope, source_episode_id, evidence_quote, status, valid_from, changed_at, changed_by)
		 VALUES ('f_raw', ?, 'work', 'e_raw', '', 'active', '2026-12-19', '2026-12-19T10:00:00Z', 'user')`,
		"token is "+testAWSKey); err != nil {
		t.Fatalf("insert raw revision: %v", err)
	}
	if err := st.PutEmbeddings(ctx, "test-model", []string{"e_raw"}, [][]float32{{1, 0}}); err != nil {
		t.Fatalf("put embeddings: %v", err)
	}
	if _, err := st.db.ExecContext(ctx, `DELETE FROM data_migrations WHERE name = ?`, scrubMigrationName); err != nil {
		t.Fatalf("clear marker: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	st, err = Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st.Close()

	ep, err := st.GetEpisode(ctx, "e_raw")
	if err != nil {
		t.Fatalf("get scrubbed episode: %v", err)
	}
	if strings.Contains(ep.Text, testAWSKey) || strings.Contains(ep.Text, "superSecret99") {
		t.Fatalf("episode text not scrubbed: %q", ep.Text)
	}
	if !strings.Contains(ep.Text, "[REDACTED:aws-key]") || !strings.Contains(ep.Text, "[REDACTED:secret]") {
		t.Fatalf("episode markers missing: %q", ep.Text)
	}
	if want := redact.Text(raw); ep.Text != want {
		t.Fatalf("scrubbed text = %q, want %q", ep.Text, want)
	}
	hits, _, err := st.Search(ctx, testAWSKey, 5, time.Time{}, time.Time{}, nil)
	if err != nil {
		t.Fatalf("search raw key: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("raw key still matches %d hits", len(hits))
	}
	hits, _, err = st.Search(ctx, "deploy", 5, time.Time{}, time.Time{}, nil)
	if err != nil || len(hits) != 1 || hits[0].EpisodeID != "e_raw" {
		t.Fatalf("redacted episode not searchable: %+v err=%v", hits, err)
	}
	var embCount int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM embeddings WHERE episode_id = 'e_raw'`).Scan(&embCount); err != nil {
		t.Fatalf("count embeddings: %v", err)
	}
	if embCount != 0 {
		t.Fatalf("stale embeddings kept: %d", embCount)
	}
	facts, err := st.ListFacts(ctx, "work", 0)
	if err != nil || len(facts) != 1 {
		t.Fatalf("facts = %+v err=%v", facts, err)
	}
	if strings.Contains(facts[0].Claim, testAWSKey) || !strings.Contains(facts[0].Claim, "[REDACTED:aws-key]") {
		t.Fatalf("fact claim not scrubbed: %q", facts[0].Claim)
	}
	var revClaim string
	if err := st.db.QueryRowContext(ctx, `SELECT claim FROM fact_revisions WHERE fact_id = 'f_raw'`).Scan(&revClaim); err != nil {
		t.Fatalf("read revision: %v", err)
	}
	if strings.Contains(revClaim, testAWSKey) {
		t.Fatalf("revision claim not scrubbed: %q", revClaim)
	}
}

func TestAddProposalAndFactRedactClaims(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "claims.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	ep, err := st.AddEpisode(ctx, Episode{Source: "test", Role: "user", Text: "plain episode"})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	p, err := st.AddProposal(ctx, Proposal{
		Claim: "deploy key " + testAWSKey + " works", Scope: "work", SourceEpisodeID: ep.ID,
	})
	if err != nil {
		t.Fatalf("add proposal: %v", err)
	}
	if strings.Contains(p.Claim, testAWSKey) || !strings.Contains(p.Claim, "[REDACTED:aws-key]") {
		t.Fatalf("proposal claim not redacted: %q", p.Claim)
	}
	f, err := st.AddFact(ctx, Fact{
		Claim: "deploy key " + testAWSKey + " works", Scope: "work", SourceEpisodeID: ep.ID,
	})
	if err != nil {
		t.Fatalf("add fact: %v", err)
	}
	if strings.Contains(f.Claim, testAWSKey) || !strings.Contains(f.Claim, "[REDACTED:aws-key]") {
		t.Fatalf("fact claim not redacted: %q", f.Claim)
	}
}
