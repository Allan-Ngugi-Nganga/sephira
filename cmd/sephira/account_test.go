package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/auth"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func TestAccountCLI(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "accounts.db")

	var out bytes.Buffer
	if err := runAccount(ctx, []string{"add", "Maverick@Example.com", "-name", "Maverick", "-db", dbPath},
		strings.NewReader("hunter2hunter2\n"), &out); err != nil {
		t.Fatalf("add: %v", err)
	}
	if !strings.Contains(out.String(), "created usr_") || !strings.Contains(out.String(), "maverick@example.com") {
		t.Fatalf("add output = %q", out.String())
	}
	fields := strings.Fields(strings.SplitN(out.String(), "created ", 2)[1])
	id := fields[0]

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	acct, err := st.GetAccountByEmail(ctx, "maverick@example.com")
	if err != nil {
		t.Fatalf("get account: %v", err)
	}
	if acct.ID != id || acct.Name != "Maverick" || !auth.Verify(acct.PasswordHash, "hunter2hunter2") {
		t.Fatalf("stored account = %+v", acct)
	}
	if auth.Verify(acct.PasswordHash, "hunter2hunter3") {
		t.Fatalf("wrong password verifies")
	}
	_ = st.Close()

	out.Reset()
	if err := runAccount(ctx, []string{"-db", dbPath, "list"}, strings.NewReader(""), &out); err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out.String(), id) || !strings.Contains(out.String(), "maverick@example.com") || !strings.Contains(out.String(), "Maverick") {
		t.Fatalf("list output = %q", out.String())
	}

	// Duplicate email.
	err = runAccount(ctx, []string{"add", "maverick@example.com", "-db", dbPath}, strings.NewReader("anotherpassword\n"), &out)
	if !errors.Is(err, store.ErrEmailTaken) {
		t.Fatalf("duplicate err = %v", err)
	}
	// Short password.
	if err := runAccount(ctx, []string{"add", "b@example.com", "-db", dbPath}, strings.NewReader("short\n"), &out); err == nil {
		t.Fatalf("short password accepted")
	}
	// No password at all.
	if err := runAccount(ctx, []string{"add", "c@example.com", "-db", dbPath}, strings.NewReader(""), &out); err == nil {
		t.Fatalf("empty stdin accepted")
	}
	// Bad email.
	if err := runAccount(ctx, []string{"add", "not-an-email", "-db", dbPath}, strings.NewReader("hunter2hunter2\n"), &out); err == nil {
		t.Fatalf("bad email accepted")
	}
	// Usage errors.
	if err := runAccount(ctx, []string{"-db", dbPath}, strings.NewReader(""), &out); err == nil {
		t.Fatalf("missing subcommand accepted")
	}
	if err := runAccount(ctx, []string{"bogus", "-db", dbPath}, strings.NewReader(""), &out); err == nil {
		t.Fatalf("unknown subcommand accepted")
	}
	if err := runAccount(ctx, []string{"add", "-db", dbPath}, strings.NewReader("x\n"), &out); err == nil {
		t.Fatalf("add without email accepted")
	}
}

func TestAccountCLIEmptyList(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "empty.db")
	var out bytes.Buffer
	if err := runAccount(ctx, []string{"list", "-db", dbPath}, strings.NewReader(""), &out); err != nil {
		t.Fatalf("list: %v", err)
	}
	if strings.TrimSpace(out.String()) != "no accounts" {
		t.Fatalf("empty list = %q", out.String())
	}
}
