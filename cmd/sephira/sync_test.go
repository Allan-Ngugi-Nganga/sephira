package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

type syncRecorder struct {
	mu       sync.Mutex
	auth     []string
	episodes int
	facts    int
	boundary int
	deleted  int
	status   int
}

func (s *syncRecorder) handler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/v1/import" || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	var in struct {
		Episodes   []json.RawMessage `json:"episodes"`
		Facts      []json.RawMessage `json:"facts"`
		Boundaries []json.RawMessage `json:"boundaries"`
		Deleted    []json.RawMessage `json:"deleted"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	s.mu.Lock()
	s.auth = append(s.auth, r.Header.Get("Authorization"))
	s.episodes += len(in.Episodes)
	s.facts += len(in.Facts)
	s.boundary += len(in.Boundaries)
	s.deleted += len(in.Deleted)
	status := s.status
	s.mu.Unlock()
	if status != 0 {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"code":"scope_denied","message":"the token does not include the sync scope"}`))
		return
	}
	resp := map[string]any{
		"episodes":   map[string]int{"received": len(in.Episodes), "imported": len(in.Episodes), "existing": 0},
		"facts":      map[string]int{"received": len(in.Facts), "imported": len(in.Facts), "existing": 0},
		"boundaries": map[string]int{"received": len(in.Boundaries), "imported": len(in.Boundaries), "existing": 0},
		"deleted":    map[string]int{"received": len(in.Deleted), "deleted": len(in.Deleted)},
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func TestSyncCLI(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "local.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	ts := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	var epID string
	for i := 0; i < 3; i++ {
		ep, err := st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", TS: ts.Add(time.Duration(i) * time.Minute), Scope: "work", Text: "episode number " + string(rune('a'+i))})
		if err != nil {
			t.Fatalf("add episode: %v", err)
		}
		epID = ep.ID
	}
	if _, err := st.AddFact(ctx, store.Fact{Claim: "A synced fact.", Scope: "work", SourceEpisodeID: epID}); err != nil {
		t.Fatalf("add fact: %v", err)
	}
	if _, err := st.AddBoundary(ctx, store.Boundary{Rule: "Never mention the sync test."}); err != nil {
		t.Fatalf("add boundary: %v", err)
	}
	_ = st.Close()

	rec := &syncRecorder{}
	tsrv := httptest.NewServer(http.HandlerFunc(rec.handler))
	defer tsrv.Close()
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("test-token\n"), 0o600); err != nil {
		t.Fatalf("write token: %v", err)
	}

	var out bytes.Buffer
	if err := runSync(ctx, []string{"-server", tsrv.URL + "/", "-db", dbPath, "-token-file", tokenFile, "-batch", "2"}, &out); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if !strings.Contains(out.String(), "synced 3/3 episodes, 1/1 facts, 1/1 boundaries") {
		t.Fatalf("output = %q", out.String())
	}
	if rec.episodes != 3 || rec.facts != 1 || rec.boundary != 1 {
		t.Fatalf("server saw episodes=%d facts=%d boundaries=%d", rec.episodes, rec.facts, rec.boundary)
	}
	if len(rec.auth) != 4 { // 2 episode batches (3 items, batch 2) + facts + boundaries
		t.Fatalf("requests = %d, want 4", len(rec.auth))
	}
	for _, a := range rec.auth {
		if a != "Bearer test-token" {
			t.Fatalf("Authorization = %q", a)
		}
	}

	// Token from the environment works too.
	t.Setenv("SEPHIRA_TOKEN", "env-token")
	out.Reset()
	if err := runSync(ctx, []string{"-server", tsrv.URL, "-db", dbPath, "-batch", "2"}, &out); err != nil {
		t.Fatalf("sync with env token: %v", err)
	}
	if rec.auth[len(rec.auth)-1] != "Bearer env-token" {
		t.Fatalf("env token not used: %q", rec.auth[len(rec.auth)-1])
	}

	// A server refusal is reported.
	t.Setenv("SEPHIRA_TOKEN", "")
	rec.status = http.StatusForbidden
	err = runSync(ctx, []string{"-server", tsrv.URL, "-db", dbPath, "-token-file", tokenFile}, &out)
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("forbidden err = %v", err)
	}
}

func TestSyncCLIValidation(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "local.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	_ = st.Close()
	var out bytes.Buffer
	t.Setenv("SEPHIRA_TOKEN", "")
	if err := runSync(ctx, []string{"-db", dbPath}, &out); err == nil {
		t.Fatalf("missing -server accepted")
	}
	if err := runSync(ctx, []string{"-server", "ftp://example.com", "-db", dbPath}, &out); err == nil {
		t.Fatalf("ftp server accepted")
	}
	if err := runSync(ctx, []string{"-server", "https://example.com", "-db", dbPath}, &out); err == nil || !strings.Contains(err.Error(), "token") {
		t.Fatalf("missing token err = %v", err)
	}
	if err := runSync(ctx, []string{"-server", "https://example.com", "-db", dbPath, "-token-file", filepath.Join(t.TempDir(), "missing")}, &out); err == nil {
		t.Fatalf("missing token file accepted")
	}
}

func TestSyncCLIPropagatesDeletion(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "local.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	ts := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	ep1, err := st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", TS: ts, Scope: "work", Text: "forget me"})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	if _, err := st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", TS: ts.Add(time.Minute), Scope: "work", Text: "keep me"}); err != nil {
		t.Fatalf("add episode: %v", err)
	}
	if _, err := st.AddFact(ctx, store.Fact{Claim: "Derived fact.", Scope: "work", SourceEpisodeID: ep1.ID}); err != nil {
		t.Fatalf("add fact: %v", err)
	}
	if kind, found, err := st.Forget(ctx, ep1.ID, "cli"); err != nil || !found || kind != store.TombstoneEpisode {
		t.Fatalf("forget: %q %v %v", kind, found, err)
	}
	_ = st.Close()

	rec := &syncRecorder{}
	tsrv := httptest.NewServer(http.HandlerFunc(rec.handler))
	defer tsrv.Close()
	t.Setenv("SEPHIRA_TOKEN", "test-token")
	var out bytes.Buffer
	if err := runSync(ctx, []string{"-server", tsrv.URL, "-db", dbPath}, &out); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if rec.deleted != 2 { // the episode plus the fact derived from it
		t.Fatalf("server saw deleted=%d, want 2", rec.deleted)
	}
	if !strings.Contains(out.String(), "2/2 deleted") {
		t.Fatalf("output = %q", out.String())
	}
	if rec.episodes != 1 { // only the kept episode is pushed
		t.Fatalf("server saw episodes=%d, want 1", rec.episodes)
	}
}
