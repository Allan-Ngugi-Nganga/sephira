package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestAccountsCreateGetList(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "accounts.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	a, err := st.CreateAccount(ctx, Account{Email: "  Maverick@Example.com ", Name: "Maverick", PasswordHash: "hash-one"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.HasPrefix(a.ID, "usr_") || a.Email != "maverick@example.com" || a.CreatedAt == "" {
		t.Fatalf("account = %+v", a)
	}
	got, err := st.GetAccount(ctx, a.ID)
	if err != nil || got.PasswordHash != "hash-one" || got.Name != "Maverick" {
		t.Fatalf("get by id: %+v, %v", got, err)
	}
	got, err = st.GetAccountByEmail(ctx, "MAVERICK@example.com")
	if err != nil || got.ID != a.ID {
		t.Fatalf("get by email: %+v, %v", got, err)
	}
	if _, err := st.GetAccount(ctx, "usr_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing account err = %v", err)
	}
	if _, err := st.GetAccountByEmail(ctx, "nobody@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing email err = %v", err)
	}

	// Duplicate email (different case) is refused.
	if _, err := st.CreateAccount(ctx, Account{Email: "MAVERICK@example.com", PasswordHash: "hash-two"}); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("duplicate email err = %v", err)
	}

	b, err := st.CreateAccount(ctx, Account{Email: "second@example.com", Name: strings.Repeat("n", 100), PasswordHash: "hash-three"})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}
	if len([]rune(b.Name)) != 80 {
		t.Fatalf("name not truncated to 80 runes: %d", len([]rune(b.Name)))
	}

	list, err := st.ListAccounts(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %v, err %v", list, err)
	}
	if list[0].PasswordHash != "" || list[1].PasswordHash != "" {
		t.Fatalf("list leaks password hashes: %+v", list)
	}
}

func TestAccountsValidation(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "accounts.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	for _, email := range []string{"", "no-at", "@example.com", "a@b", "a b@example.com", "a@example..com", "<a@example.com>"} {
		if _, err := st.CreateAccount(ctx, Account{Email: email, PasswordHash: "h"}); err == nil {
			t.Fatalf("email %q accepted", email)
		}
	}
	if _, err := st.CreateAccount(ctx, Account{Email: "ok@example.com"}); err == nil {
		t.Fatalf("empty password hash accepted")
	}
}

func TestMigrationV10Columns(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "v10.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	if err := st.CreateOAuthClient(ctx, OAuthClient{ClientID: "cli_1", Name: "x", RedirectURIs: []string{"http://127.0.0.1:1/cb"}}); err != nil {
		t.Fatalf("client: %v", err)
	}
	if err := st.CreateGrant(ctx, Grant{ID: "gnt_1", ClientID: "cli_1", Scopes: "read:work", UserID: "usr_1"}); err != nil {
		t.Fatalf("grant: %v", err)
	}
	g, err := st.GetGrant(ctx, "gnt_1")
	if err != nil || g.UserID != "usr_1" {
		t.Fatalf("grant user_id = %q, err %v", g.UserID, err)
	}
}
