package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func TestBoundaryCLI(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "boundary.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	_ = st.Close()

	var out bytes.Buffer
	if err := runBoundary(ctx, []string{"add", "Never mention my", "salary.", "-scope", "work", "-db", dbPath}, &out); err != nil {
		t.Fatalf("add scoped: %v", err)
	}
	if !strings.Contains(out.String(), "added b_") || !strings.Contains(out.String(), "(work)") || !strings.Contains(out.String(), "Never mention my salary.") {
		t.Fatalf("add output = %q", out.String())
	}
	scopedID := strings.Fields(out.String())[1]

	out.Reset()
	if err := runBoundary(ctx, []string{"-db", dbPath, "add", "Never discuss my location."}, &out); err != nil {
		t.Fatalf("add global: %v", err)
	}
	if !strings.Contains(out.String(), "(all scopes)") {
		t.Fatalf("add global output = %q", out.String())
	}

	out.Reset()
	if err := runBoundary(ctx, []string{"list", "-db", dbPath}, &out); err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, want := range []string{scopedID, "active", "work", "Never mention my salary.", "all", "Never discuss my location."} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("list output missing %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	if err := runBoundary(ctx, []string{"remove", scopedID, "-db", dbPath}, &out); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if !strings.Contains(out.String(), "removed "+scopedID) {
		t.Fatalf("remove output = %q", out.String())
	}

	out.Reset()
	if err := runBoundary(ctx, []string{"remove", scopedID, "-db", dbPath}, &out); err != nil {
		t.Fatalf("remove again: %v", err)
	}
	if !strings.Contains(out.String(), "already removed") {
		t.Fatalf("second remove output = %q", out.String())
	}

	if err := runBoundary(ctx, []string{"remove", "b_missing", "-db", dbPath}, &out); err == nil {
		t.Fatalf("removing a missing boundary should error")
	}
	if err := runBoundary(ctx, []string{"bogus", "-db", dbPath}, &out); err == nil {
		t.Fatalf("unknown subcommand should error")
	}
	if err := runBoundary(ctx, []string{"add", "-db", dbPath}, &out); err == nil {
		t.Fatalf("add without a rule should error")
	}
	if err := runBoundary(ctx, []string{"add", "Some rule", "-scope", "nope", "-db", dbPath}, &out); err == nil {
		t.Fatalf("unknown scope should error")
	}
}

func TestBoundaryCLIEmpty(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "empty-boundary.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	_ = st.Close()
	var out bytes.Buffer
	if err := runBoundary(ctx, []string{"list", "-db", dbPath}, &out); err != nil {
		t.Fatalf("list: %v", err)
	}
	if strings.TrimSpace(out.String()) != "no boundaries" {
		t.Fatalf("empty list = %q", out.String())
	}
}
