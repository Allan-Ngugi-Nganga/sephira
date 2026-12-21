package pgstore

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// testEnv creates a throwaway database owned by the admin DSN, creates the
// sephira_app role, runs Migrate and returns the app-role DSN.
// Set SEPHIRA_TEST_PG_DSN to a superuser DSN on a maintenance database, e.g.
// postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable
func testEnv(t *testing.T) (adminDSN, appDSN string) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("SEPHIRA_TEST_PG_DSN"))
	if base == "" {
		t.Skip("SEPHIRA_TEST_PG_DSN not set")
	}
	ctx := context.Background()
	adminConn, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	defer adminConn.Close(ctx)
	if _, err := adminConn.Exec(ctx, `DROP DATABASE IF EXISTS sephira_test WITH (FORCE)`); err != nil {
		t.Fatalf("drop db: %v", err)
	}
	if _, err := adminConn.Exec(ctx, `CREATE DATABASE sephira_test`); err != nil {
		t.Fatalf("create db: %v", err)
	}
	if _, err := adminConn.Exec(ctx, `DO $$ BEGIN
		IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'sephira_app') THEN
			CREATE ROLE sephira_app LOGIN PASSWORD 'sephira_app';
		ELSE
			ALTER ROLE sephira_app LOGIN PASSWORD 'sephira_app';
		END IF;
	END $$`); err != nil {
		t.Fatalf("role: %v", err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	u.Path = "/sephira_test"
	adminDSN = u.String()
	if err := Migrate(ctx, adminDSN); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	u.User = url.UserPassword("sephira_app", "sephira_app")
	appDSN = u.String()
	return adminDSN, appDSN
}

func TestControlPlane(t *testing.T) {
	_, appDSN := testEnv(t)
	ctx := context.Background()
	ctrl, err := Open(ctx, appDSN)
	if err != nil {
		t.Fatalf("open control: %v", err)
	}
	defer ctrl.Close()

	a, err := ctrl.CreateAccount(ctx, store.Account{Email: " Alice@Example.com ", Name: "Alice", PasswordHash: "hash"})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	if a.ID == "" || a.Email != "alice@example.com" || a.CreatedAt == "" {
		t.Fatalf("account = %+v", a)
	}
	if _, err := ctrl.CreateAccount(ctx, store.Account{Email: "alice@example.com", PasswordHash: "x"}); !errors.Is(err, store.ErrEmailTaken) {
		t.Fatalf("duplicate email err = %v, want ErrEmailTaken", err)
	}
	got, err := ctrl.GetAccountByEmail(ctx, "ALICE@example.com")
	if err != nil || got.ID != a.ID || got.PasswordHash != "hash" {
		t.Fatalf("by email = %+v, err %v", got, err)
	}
	if _, err := ctrl.GetAccount(ctx, "usr_missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing account err = %v", err)
	}

	now := time.Now().UTC()
	if err := ctrl.CreateSession(ctx, "sesshash", a.ID, now, time.Hour); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if id, err := ctrl.SessionAccount(ctx, "sesshash", now.Add(time.Minute)); err != nil || id != a.ID {
		t.Fatalf("session account = %q, %v", id, err)
	}
	if _, err := ctrl.SessionAccount(ctx, "sesshash", now.Add(2*time.Hour)); !errors.Is(err, store.ErrSessionInvalid) {
		t.Fatalf("expired session err = %v", err)
	}
	if err := ctrl.RevokeSession(ctx, "sesshash", now); err != nil {
		t.Fatalf("revoke session: %v", err)
	}
	if _, err := ctrl.SessionAccount(ctx, "sesshash", now.Add(time.Minute)); !errors.Is(err, store.ErrSessionInvalid) {
		t.Fatalf("revoked session err = %v", err)
	}

	// OAuth: client, grant, auth code, refresh rotation, access token.
	if err := ctrl.CreateOAuthClient(ctx, store.OAuthClient{ClientID: "cli_1", Name: "Test", RedirectURIs: []string{"http://127.0.0.1:9/cb"}}); err != nil {
		t.Fatalf("create client: %v", err)
	}
	cl, err := ctrl.GetOAuthClient(ctx, "cli_1")
	if err != nil || len(cl.RedirectURIs) != 1 || cl.RedirectURIs[0] != "http://127.0.0.1:9/cb" {
		t.Fatalf("client = %+v, err %v", cl, err)
	}
	if err := ctrl.CreateGrant(ctx, store.Grant{ID: "gnt_1", ClientID: "cli_1", UserID: a.ID, Scopes: "openid read:work"}); err != nil {
		t.Fatalf("create grant: %v", err)
	}
	g, err := ctrl.GetGrant(ctx, "gnt_1")
	if err != nil || g.UserID != a.ID || g.RevokedAt != "" {
		t.Fatalf("grant = %+v, err %v", g, err)
	}
	exp := now.Add(10 * time.Minute)
	if err := ctrl.CreateAuthCode(ctx, store.AuthCode{CodeHash: "codehash", ClientID: "cli_1", GrantID: "gnt_1", Scopes: "openid read:work", RedirectURI: "http://127.0.0.1:9/cb", CodeChallenge: "chal", ExpiresAt: exp}); err != nil {
		t.Fatalf("create code: %v", err)
	}
	if _, err := ctrl.ConsumeAuthCode(ctx, "codehash", "cli_1", "http://127.0.0.1:9/cb", "wrong", now); err == nil {
		t.Fatalf("wrong PKCE accepted")
	}
	code, err := ctrl.ConsumeAuthCode(ctx, "codehash", "cli_1", "http://127.0.0.1:9/cb", "chal", now)
	if err != nil || code.GrantID != "gnt_1" || code.Nonce != "" {
		t.Fatalf("consume code = %+v, err %v", code, err)
	}
	if _, err := ctrl.ConsumeAuthCode(ctx, "codehash", "cli_1", "http://127.0.0.1:9/cb", "chal", now); err == nil {
		t.Fatalf("code reuse accepted")
	}

	if err := ctrl.CreateRefreshToken(ctx, "rt1", "gnt_1", "cli_1", now.Add(24*time.Hour), now); err != nil {
		t.Fatalf("create refresh: %v", err)
	}
	rt, err := ctrl.RotateRefreshToken(ctx, "rt1", "rt2", now.Add(48*time.Hour), now)
	if err != nil || rt.GrantID != "gnt_1" {
		t.Fatalf("rotate = %+v, err %v", rt, err)
	}
	if _, err := ctrl.RotateRefreshToken(ctx, "rt1", "rt3", now.Add(48*time.Hour), now); err == nil {
		t.Fatalf("rotated-away refresh token accepted")
	}
	if id, err := ctrl.RevokeRefreshToken(ctx, "rt2"); err != nil || id != "gnt_1" {
		t.Fatalf("revoke refresh = %q, %v", id, err)
	}

	if err := ctrl.CreateAccessToken(ctx, "jti1", "gnt_1", "cli_1", exp, now); err != nil {
		t.Fatalf("create access: %v", err)
	}
	if gid, err := ctrl.AccessTokenGrant(ctx, "jti1", now); err != nil || gid != "gnt_1" {
		t.Fatalf("access token grant = %q, %v", gid, err)
	}
	if ok, err := ctrl.RevokeGrant(ctx, "gnt_1"); err != nil || !ok {
		t.Fatalf("revoke grant = %v, %v", ok, err)
	}
	if _, err := ctrl.AccessTokenGrant(ctx, "jti1", now); err == nil {
		t.Fatalf("token of revoked grant accepted")
	}
	if err := ctrl.CreateAccessToken(ctx, "jti2", "gnt_1", "cli_1", exp, now); err != nil {
		t.Fatalf("create access 2: %v", err)
	}
	if err := ctrl.RevokeAccessToken(ctx, "jti2"); err != nil {
		t.Fatalf("revoke access: %v", err)
	}
}

func TestRLSIsolation(t *testing.T) {
	_, appDSN := testEnv(t)
	ctx := context.Background()
	ctrl, err := Open(ctx, appDSN)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer ctrl.Close()
	a, err := ctrl.ForAccount(ctx, "usr_alice")
	if err != nil {
		t.Fatalf("for alice: %v", err)
	}
	defer a.Close()
	b, err := ctrl.ForAccount(ctx, "usr_bob")
	if err != nil {
		t.Fatalf("for bob: %v", err)
	}
	defer b.Close()

	now := time.Now().UTC()
	if _, err := a.ImportEpisode(ctx, store.Episode{ID: "e_a1", Source: "test", Role: "user", TS: now, Scope: "work", Text: "alice secret zebra plan"}); err != nil {
		t.Fatalf("a episode: %v", err)
	}
	if _, err := b.ImportEpisode(ctx, store.Episode{ID: "e_b1", Source: "test", Role: "user", TS: now, Scope: "work", Text: "bob secret zebra plan"}); err != nil {
		t.Fatalf("b episode: %v", err)
	}
	if _, err := a.ImportFact(ctx, store.Fact{ID: "f_a1", Claim: "Alice fact", Scope: "work", SourceEpisodeID: "e_a1"}); err != nil {
		t.Fatalf("a fact: %v", err)
	}
	if _, err := a.ImportBoundary(ctx, store.Boundary{ID: "b_a1", Rule: "Never mention alice"}); err != nil {
		t.Fatalf("a boundary: %v", err)
	}
	if err := a.AppendAudit(ctx, store.AuditEntry{Actor: "test", Action: "search", Scope: "work"}); err != nil {
		t.Fatalf("a audit: %v", err)
	}
	if err := b.AppendAudit(ctx, store.AuditEntry{Actor: "test", Action: "search", Scope: "work"}); err != nil {
		t.Fatalf("b audit: %v", err)
	}

	// Unfiltered queries see only the pinned account's rows (RLS, not WHERE).
	hitsA, _, err := a.Search(ctx, "zebra", 10, time.Time{}, time.Time{}, nil)
	if err != nil || len(hitsA) != 1 || hitsA[0].EpisodeID != "e_a1" {
		t.Fatalf("alice search = %+v, err %v", hitsA, err)
	}
	hitsB, _, err := b.Search(ctx, "zebra", 10, time.Time{}, time.Time{}, nil)
	if err != nil || len(hitsB) != 1 || hitsB[0].EpisodeID != "e_b1" {
		t.Fatalf("bob search = %+v, err %v", hitsB, err)
	}
	if _, err := a.GetEpisode(ctx, "e_b1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("alice can read bob's episode: %v", err)
	}
	if facts, err := b.ListFacts(ctx, "", 0); err != nil || len(facts) != 0 {
		t.Fatalf("bob sees alice's facts: %+v err %v", facts, err)
	}
	if bs, err := b.ActiveBoundariesFor(ctx, "work"); err != nil || len(bs) != 0 {
		t.Fatalf("bob sees alice's boundaries: %+v err %v", bs, err)
	}
	if rows, err := b.ListAudit(ctx, 0); err != nil || len(rows) != 1 || rows[0].Actor != "test" {
		t.Fatalf("bob audit = %+v err %v", rows, err)
	}
	// The control store has no sephira.account_id set: data tables look empty.
	if hits, _, err := ctrl.Search(ctx, "zebra", 10, time.Time{}, time.Time{}, nil); err == nil {
		t.Fatalf("control store data query should be refused, got %+v", hits)
	}
	if facts, _ := ctrl.ListFacts(ctx, "", 0); len(facts) != 0 {
		t.Fatalf("control store sees facts: %+v", facts)
	}
}

func TestDataConformance(t *testing.T) {
	_, appDSN := testEnv(t)
	ctx := context.Background()
	ctrl, err := Open(ctx, appDSN)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer ctrl.Close()
	s, err := ctrl.ForAccount(ctx, "usr_data")
	if err != nil {
		t.Fatalf("for account: %v", err)
	}
	defer s.Close()
	now := time.Now().UTC().Truncate(time.Second)

	ep1, err := s.ImportEpisode(ctx, store.Episode{ID: "e_1", Source: "src", Role: "user", TS: now.Add(-2 * time.Hour), Scope: "work", Text: "the cat sat on the mat with a red token sk-abc123"})
	if err != nil || !ep1 {
		t.Fatalf("import ep1 = %v, %v", ep1, err)
	}
	if ok, err := s.ImportEpisode(ctx, store.Episode{ID: "e_1", Source: "src", Role: "user", TS: now, Scope: "work", Text: "dup"}); err != nil || ok {
		t.Fatalf("duplicate import = %v, %v", ok, err)
	}
	if _, err := s.ImportEpisode(ctx, store.Episode{ID: "e_2", Source: "src", Role: "assistant", TS: now, Scope: "projects", Text: "quarterly tax filings for the company"}); err != nil {
		t.Fatalf("import ep2: %v", err)
	}
	if got, err := s.GetEpisode(ctx, "e_1"); err != nil || !strings.Contains(got.Text, "cat sat") || got.Scope != "work" || got.TS.IsZero() {
		t.Fatalf("get episode = %+v, err %v", got, err)
	}

	// Facts, revisions via ImportFact, validity.
	if ok, err := s.ImportFact(ctx, store.Fact{ID: "f_1", Claim: "Cat lives on the mat", Scope: "work", SourceEpisodeID: "e_1", Key: "cat", EvidenceQuote: "cat sat on the mat"}); err != nil || !ok {
		t.Fatalf("import fact = %v, %v", ok, err)
	}
	if ok, err := s.ImportFact(ctx, store.Fact{ID: "f_2", Claim: "Bad status", Scope: "work", SourceEpisodeID: "e_1", Status: "superseded"}); err == nil || ok {
		t.Fatalf("non-active fact import accepted")
	}
	facts, err := s.ListFacts(ctx, "work", 0)
	if err != nil || len(facts) != 1 || facts[0].ID != "f_1" || facts[0].Key != "cat" {
		t.Fatalf("list facts = %+v, err %v", facts, err)
	}
	if f, ok, err := s.ActiveFactByKey(ctx, "work", "cat"); err != nil || !ok || f.ID != "f_1" {
		t.Fatalf("active fact by key = %+v %v %v", f, ok, err)
	}
	if _, ok, err := s.ActiveFactByKey(ctx, "work", ""); err != nil || ok {
		t.Fatalf("empty key matched")
	}
	if v, err := s.FactValidity(ctx, facts[0]); err != nil || v != store.ValidityValid {
		t.Fatalf("validity valid = %q, %v", v, err)
	}
	if v, err := s.FactValidity(ctx, store.Fact{SourceEpisodeID: "e_1", EvidenceQuote: "not in the text"}); err != nil || v != store.ValidityStale {
		t.Fatalf("validity stale = %q, %v", v, err)
	}
	if v, err := s.FactValidity(ctx, store.Fact{SourceEpisodeID: "e_missing"}); err != nil || v != store.ValidityUnverifiable {
		t.Fatalf("validity unverifiable = %q, %v", v, err)
	}

	// Proposals.
	p, err := s.AddProposal(ctx, store.Proposal{Claim: "Proposed fact", Scope: "work", SourceEpisodeID: "e_1"})
	if err != nil || p.ID == "" || p.Status != store.ProposalPending || p.CreatedAt == "" || p.ExpiresAt == "" {
		t.Fatalf("proposal = %+v, err %v", p, err)
	}

	// Boundaries.
	if ok, err := s.ImportBoundary(ctx, store.Boundary{ID: "b_1", Rule: "Never mention the cat", Scope: ""}); err != nil || !ok {
		t.Fatalf("import boundary = %v, %v", ok, err)
	}
	if ok, err := s.ImportBoundary(ctx, store.Boundary{ID: "b_2", Rule: "No", Scope: "nope"}); err == nil || ok {
		t.Fatalf("invalid boundary scope accepted")
	}
	if bs, err := s.ActiveBoundariesFor(ctx, "work"); err != nil || len(bs) != 1 || bs[0].Rule != "Never mention the cat" {
		t.Fatalf("boundaries = %+v err %v", bs, err)
	}

	// Recent episodes.
	recent, err := s.RecentEpisodes(ctx, "work", 10)
	if err != nil || len(recent) != 1 || recent[0].ID != "e_1" {
		t.Fatalf("recent = %+v err %v", recent, err)
	}

	// Full-text search, scope and time filters.
	hits, trunc, err := s.Search(ctx, "cat", 10, time.Time{}, time.Time{}, nil)
	if err != nil || len(hits) != 1 || hits[0].EpisodeID != "e_1" || trunc {
		t.Fatalf("search cat = %+v trunc %v err %v", hits, trunc, err)
	}
	if hits, _, err := s.Search(ctx, "tax", 10, time.Time{}, time.Time{}, nil); err != nil || len(hits) != 1 || hits[0].EpisodeID != "e_2" {
		t.Fatalf("search tax = %+v err %v", hits, err)
	}
	if hits, _, err := s.Search(ctx, "tax", 10, time.Time{}, time.Time{}, []string{"work"}); err != nil || len(hits) != 0 {
		t.Fatalf("scope filter failed: %+v err %v", hits, err)
	}
	if hits, _, err := s.Search(ctx, "cat", 10, now.Add(-time.Hour), time.Time{}, nil); err != nil || len(hits) != 0 {
		t.Fatalf("since filter failed: %+v err %v", hits, err)
	}
	if hits, _, err := s.Search(ctx, "cat", 1, time.Time{}, time.Time{}, nil); err != nil || len(hits) != 1 {
		t.Fatalf("limit 1: %+v err %v", hits, err)
	}
	if hits, _, err := s.Search(ctx, "!!!", 10, time.Time{}, time.Time{}, nil); err != nil || len(hits) != 0 {
		t.Fatalf("empty query = %+v err %v", hits, err)
	}

	// (No vectors yet: hybrid falls back to keyword.)
	hh, err := s.SearchHybrid(ctx, "cat", []float32{1, 0}, "test-model", 10, time.Time{}, time.Time{}, nil)
	if err != nil || len(hh) != 1 || hh[0].EpisodeID != "e_1" {
		t.Fatalf("hybrid fallback = %+v err %v", hh, err)
	}
	if err := s.PutEmbeddings(ctx, "test-model", []string{"e_1", "e_2"}, [][]float32{{1, 0}, {0, 1}}); err != nil {
		t.Fatalf("put embeddings: %v", err)
	}
	vec, err := s.SearchVector(ctx, "test-model", []float32{0.9, 0.1}, 10, time.Time{}, time.Time{}, nil)
	if err != nil || len(vec) != 2 || vec[0].EpisodeID != "e_1" {
		t.Fatalf("vector = %+v err %v", vec, err)
	}
	if vec, err := s.SearchVector(ctx, "test-model", []float32{0.9, 0.1}, 10, time.Time{}, time.Time{}, []string{"projects"}); err != nil || len(vec) != 1 || vec[0].EpisodeID != "e_2" {
		t.Fatalf("vector scope filter = %+v err %v", vec, err)
	}
	hh, err = s.SearchHybrid(ctx, "cat", []float32{1, 0}, "test-model", 10, time.Time{}, time.Time{}, nil)
	if err != nil || len(hh) == 0 || hh[0].EpisodeID != "e_1" {
		t.Fatalf("hybrid = %+v err %v", hh, err)
	}

	// Commits helper returns empty (no commits imported).
	if cs, err := s.CommitsForEpisode(ctx, "e_1"); err != nil || len(cs) != 0 {
		t.Fatalf("commits = %+v err %v", cs, err)
	}

	// Audit: two appends form a verifiable chain; listing is newest first.
	for i, act := range []string{"search", "read"} {
		if err := s.AppendAudit(ctx, store.AuditEntry{TS: now.Format(time.RFC3339), Actor: "http:cli", Action: act, Scope: "work", ResultIDs: []string{"e_1"}, ResultCount: 1}); err != nil {
			t.Fatalf("audit %d: %v", i, err)
		}
	}
	log, err := s.ListAudit(ctx, 1)
	if err != nil || len(log) != 1 || log[0].Seq != 2 || log[0].Action != "read" {
		t.Fatalf("audit limit = %+v err %v", log, err)
	}
	all, _ := s.ListAudit(ctx, 0)
	if len(all) != 2 || all[1].PrevHash != "" || all[0].PrevHash != all[1].Hash || all[1].Seq != 1 {
		t.Fatalf("audit chain rows = %+v", all)
	}
	// Recomputed hashes match store.AuditHash.
	for _, row := range all {
		want, err := store.AuditHash(row.PrevHash, store.AuditEntry{Seq: row.Seq, TS: row.TS, Actor: row.Actor, Action: row.Action, Scope: row.Scope, QueryHash: row.QueryHash, ResultIDs: row.ResultIDs, ResultCount: row.ResultCount, PrevHash: row.PrevHash})
		if err != nil || want != row.Hash {
			t.Fatalf("audit hash mismatch at seq %d: want %s got %s", row.Seq, want, row.Hash)
		}
	}

	// Tombstones: deleting e_1 removes the fact it sourced; re-applying is a no-op.
	removed, err := s.ApplyTombstones(ctx, []store.Tombstone{{ID: "e_1", Kind: store.TombstoneEpisode}})
	if err != nil || removed != 1 {
		t.Fatalf("apply tombstones = %d, %v", removed, err)
	}
	if _, err := s.GetEpisode(ctx, "e_1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("episode survived tombstone: %v", err)
	}
	if fs, _ := s.ListFacts(ctx, "work", 0); len(fs) != 0 {
		t.Fatalf("derived fact survived tombstone: %+v", fs)
	}
	if removed, err := s.ApplyTombstones(ctx, []store.Tombstone{{ID: "e_1", Kind: store.TombstoneEpisode}}); err != nil || removed != 0 {
		t.Fatalf("second tombstone = %d, %v", removed, err)
	}
	if _, err := s.ApplyTombstones(ctx, []store.Tombstone{{ID: "x", Kind: "boundary"}}); err == nil {
		t.Fatalf("unknown tombstone kind accepted")
	}
	_ = fmt.Sprintf
}
