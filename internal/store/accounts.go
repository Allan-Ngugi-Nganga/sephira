package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Account is a hosted Sephira user. PasswordHash is never serialised.
type Account struct {
	ID           string `json:"id"`
	Email        string `json:"email"`
	Name         string `json:"name,omitempty"`
	PasswordHash string `json:"-"`
	CreatedAt    string `json:"created_at"`
}

// ErrEmailTaken is returned when an account with the same email exists.
var ErrEmailTaken = errors.New("email already registered")

// NormalizeEmail lowercases and trims an email address.
func NormalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func validEmail(s string) bool {
	if len(s) < 3 || len(s) > 254 || strings.ContainsAny(s, " \t\r\n<>\"'") {
		return false
	}
	at := strings.LastIndex(s, "@")
	if at <= 0 || at >= len(s)-1 {
		return false
	}
	domain := s[at+1:]
	return strings.Contains(domain, ".") && !strings.HasPrefix(domain, ".") &&
		!strings.HasSuffix(domain, ".") && !strings.Contains(domain, "..")
}

// CreateAccount stores a new account with an already-hashed password. The
// email is normalised; a duplicate email returns ErrEmailTaken.
func (s *Store) CreateAccount(ctx context.Context, acct Account) (Account, error) {
	acct.Email = NormalizeEmail(acct.Email)
	acct.Name = strings.TrimSpace(acct.Name)
	if !validEmail(acct.Email) {
		return Account{}, errors.New("invalid email address")
	}
	if acct.PasswordHash == "" {
		return Account{}, errors.New("password hash is required")
	}
	if utf8.RuneCountInString(acct.Name) > 80 {
		acct.Name = string([]rune(acct.Name)[:80])
	}
	if acct.ID == "" {
		id, err := randomID("usr_")
		if err != nil {
			return Account{}, err
		}
		acct.ID = id
	}
	if acct.CreatedAt == "" {
		acct.CreatedAt = formatTS(time.Now())
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO accounts(id, email, name, password_hash, created_at) VALUES (?, ?, ?, ?, ?)`,
		acct.ID, acct.Email, acct.Name, acct.PasswordHash, acct.CreatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return Account{}, ErrEmailTaken
		}
		return Account{}, fmt.Errorf("insert account: %w", err)
	}
	return acct, nil
}

const accountColumns = `id, email, name, password_hash, created_at`

func scanAccount(r rowScanner) (Account, error) {
	var a Account
	if err := r.Scan(&a.ID, &a.Email, &a.Name, &a.PasswordHash, &a.CreatedAt); err != nil {
		return Account{}, err
	}
	return a, nil
}

// GetAccount returns the account with the given id.
func (s *Store) GetAccount(ctx context.Context, id string) (Account, error) {
	a, err := scanAccount(s.db.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM accounts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("get account: %w", err)
	}
	return a, nil
}

// GetAccountByEmail returns the account with the given email (case-insensitive).
func (s *Store) GetAccountByEmail(ctx context.Context, email string) (Account, error) {
	a, err := scanAccount(s.db.QueryRowContext(ctx,
		`SELECT `+accountColumns+` FROM accounts WHERE email = ?`, NormalizeEmail(email)))
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("get account: %w", err)
	}
	return a, nil
}

// ListAccounts returns every account ordered by creation time.
func (s *Store) ListAccounts(ctx context.Context) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, email, name, created_at FROM accounts ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	defer rows.Close()
	out := []Account{}
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.ID, &a.Email, &a.Name, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan account: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("account rows: %w", err)
	}
	return out, nil
}
