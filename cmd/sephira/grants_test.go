package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func TestGrantsListAndRevoke(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "grants.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if err := st.CreateOAuthClient(ctx, store.OAuthClient{ClientID: "cli_1", Name: "Cursor", RedirectURIs: []string{"http://127.0.0.1:9999/cb"}}); err != nil {
		t.Fatalf("client: %v", err)
	}
	if err := st.CreateGrant(ctx, store.Grant{ID: "gnt_active", ClientID: "cli_1", Scopes: "read:work read:projects", Label: "Cursor on my Mac"}); err != nil {
		t.Fatalf("grant active: %v", err)
	}
	if err := st.CreateGrant(ctx, store.Grant{ID: "gnt_old", ClientID: "cli_1", Scopes: "read:work"}); err != nil {
		t.Fatalf("grant old: %v", err)
	}
	if _, err := st.RevokeGrant(ctx, "gnt_old"); err != nil {
		t.Fatalf("revoke old: %v", err)
	}
	_ = st.Close()

	var out bytes.Buffer
	if err := runGrants(ctx, []string{"-db", dbPath}, &out); err != nil {
		t.Fatalf("list: %v", err)
	}
	text := out.String()
	for _, want := range []string{"gnt_active", "active", "read:work read:projects", "Cursor on my Mac", "gnt_old", "revoked"} {
		if !strings.Contains(text, want) {
			t.Fatalf("list output missing %q:\n%s", want, text)
		}
	}

	out.Reset()
	if err := runGrants(ctx, []string{"-db", dbPath, "revoke", "gnt_active"}, &out); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if !strings.Contains(out.String(), "revoked gnt_active") {
		t.Fatalf("revoke output = %q", out.String())
	}

	// Revoking again reports the earlier revocation.
	out.Reset()
	if err := runGrants(ctx, []string{"-db", dbPath, "revoke", "gnt_active"}, &out); err != nil {
		t.Fatalf("revoke again: %v", err)
	}
	if !strings.Contains(out.String(), "already revoked") {
		t.Fatalf("second revoke output = %q", out.String())
	}

	if err := runGrants(ctx, []string{"-db", dbPath, "revoke", "gnt_missing"}, &out); err == nil {
		t.Fatalf("revoking a missing grant should error")
	}
	if err := runGrants(ctx, []string{"-db", dbPath, "bogus"}, &out); err == nil {
		t.Fatalf("unknown subcommand should error")
	}
	if err := runGrants(ctx, []string{"-db", dbPath, "revoke"}, &out); err == nil {
		t.Fatalf("revoke without id should error")
	}
}

func TestGrantsListEmpty(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "empty.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	_ = st.Close()
	var out bytes.Buffer
	if err := runGrants(ctx, []string{"-db", dbPath}, &out); err != nil {
		t.Fatalf("list: %v", err)
	}
	if strings.TrimSpace(out.String()) != "no grants" {
		t.Fatalf("empty list = %q", out.String())
	}
}
