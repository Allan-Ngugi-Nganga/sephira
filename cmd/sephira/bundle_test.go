package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func seedBundleStore(t *testing.T, ctx context.Context, path string) {
	t.Helper()
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	ts := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	ep, err := st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", TS: ts, Scope: "work", Text: "bundle episode one"})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	if _, err := st.AddEpisode(ctx, store.Episode{Source: "test", Role: "assistant", TS: ts.Add(time.Minute), Scope: "projects", Text: "bundle episode two"}); err != nil {
		t.Fatalf("add episode: %v", err)
	}
	if _, err := st.AddFact(ctx, store.Fact{Claim: "Bundle fact.", Scope: "work", SourceEpisodeID: ep.ID}); err != nil {
		t.Fatalf("add fact: %v", err)
	}
	if _, err := st.AddBoundary(ctx, store.Boundary{Rule: "Never mention the bundle."}); err != nil {
		t.Fatalf("add boundary: %v", err)
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src := filepath.Join(dir, "src.db")
	dst := filepath.Join(dir, "dst.db")
	bundle := filepath.Join(dir, "nested", "bundle.json")
	seedBundleStore(t, ctx, src)

	var out bytes.Buffer
	if err := runExport(ctx, []string{"-db", src, "-out", bundle}, &out); err != nil {
		t.Fatalf("export: %v", err)
	}
	if !strings.Contains(out.String(), "exported 2 episodes, 1 facts, 1 boundaries") {
		t.Fatalf("export output = %q", out.String())
	}
	info, err := os.Stat(bundle)
	if err != nil {
		t.Fatalf("stat bundle: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("bundle mode = %v, want 0600", info.Mode().Perm())
	}

	out.Reset()
	if err := runImport(ctx, []string{"-db", dst, "-in", bundle}, &out); err != nil {
		t.Fatalf("import: %v", err)
	}
	if !strings.Contains(out.String(), "imported 2/2 episodes, 1/1 facts, 1/1 boundaries (0 already present)") {
		t.Fatalf("import output = %q", out.String())
	}

	// Second import is a no-op.
	out.Reset()
	if err := runImport(ctx, []string{"-db", dst, "-in", bundle}, &out); err != nil {
		t.Fatalf("second import: %v", err)
	}
	if !strings.Contains(out.String(), "imported 0/2 episodes, 0/1 facts, 0/1 boundaries (4 already present)") {
		t.Fatalf("second import output = %q", out.String())
	}

	// The destination holds the same rows.
	st, err := store.Open(ctx, dst)
	if err != nil {
		t.Fatalf("open dst: %v", err)
	}
	defer st.Close()
	eps, err := st.AllEpisodes(ctx)
	if err != nil || len(eps) != 2 {
		t.Fatalf("dst episodes = %d, err %v", len(eps), err)
	}
	if eps[0].Text != "bundle episode one" || eps[0].Scope != "work" {
		t.Fatalf("dst episode = %+v", eps[0])
	}
	facts, err := st.ListFacts(ctx, "", 0)
	if err != nil || len(facts) != 1 || facts[0].Claim != "Bundle fact." {
		t.Fatalf("dst facts = %+v, err %v", facts, err)
	}
	bs, err := st.ListBoundaries(ctx, false)
	if err != nil || len(bs) != 1 || bs[0].Rule != "Never mention the bundle." {
		t.Fatalf("dst boundaries = %+v, err %v", bs, err)
	}
}

func TestImportRejectsBadBundles(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{"version":99,"episodes":[]}`), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	var out bytes.Buffer
	if err := runImport(ctx, []string{"-db", filepath.Join(dir, "x.db"), "-in", bad}, &out); err == nil || !strings.Contains(err.Error(), "version") {
		t.Fatalf("bad version err = %v", err)
	}
	if err := os.WriteFile(bad, []byte(`not json`), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := runImport(ctx, []string{"-db", filepath.Join(dir, "x.db"), "-in", bad}, &out); err == nil {
		t.Fatalf("invalid json accepted")
	}
	if err := runExport(ctx, []string{"-db", filepath.Join(dir, "x.db")}, &out); err == nil {
		t.Fatalf("export without -out accepted")
	}
	if err := runImport(ctx, []string{"-db", filepath.Join(dir, "x.db")}, &out); err == nil {
		t.Fatalf("import without -in accepted")
	}
}
