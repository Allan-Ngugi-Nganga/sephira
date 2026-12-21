package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// ErrSessionInvalid is returned for a session token that is unknown, expired
// or revoked.
var ErrSessionInvalid = errors.New("session invalid")

// SessionTokenHash is the SHA-256 hex digest stored for a session cookie.
// Raw session tokens are never stored.
func SessionTokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CreateSession stores the hash of a session token for an account.
func (s *Store) CreateSession(ctx context.Context, tokenHash, accountID string, now time.Time, ttl time.Duration) error {
	if tokenHash == "" || accountID == "" {
		return errors.New("session hash and account id are required")
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions(token_hash, account_id, created_at, expires_at, revoked_at) VALUES (?, ?, ?, ?, '')`,
		tokenHash, accountID, formatTS(now), formatTS(now.Add(ttl)))
	if err != nil {
		return fmt.Errorf("insert session: %w", err)
	}
	return nil
}

// SessionAccount returns the account id for a live session token hash.
func (s *Store) SessionAccount(ctx context.Context, tokenHash string, now time.Time) (string, error) {
	var accountID, exp, revoked string
	err := s.db.QueryRowContext(ctx,
		`SELECT account_id, expires_at, revoked_at FROM sessions WHERE token_hash = ?`, tokenHash).
		Scan(&accountID, &exp, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrSessionInvalid
	}
	if err != nil {
		return "", fmt.Errorf("get session: %w", err)
	}
	if revoked != "" {
		return "", ErrSessionInvalid
	}
	expiresAt, err := parseTS(exp)
	if err != nil {
		return "", fmt.Errorf("session expiry: %w", err)
	}
	if !expiresAt.After(now) {
		return "", ErrSessionInvalid
	}
	return accountID, nil
}

// RevokeSession marks a session revoked. Unknown tokens are ignored.
func (s *Store) RevokeSession(ctx context.Context, tokenHash string, now time.Time) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE sessions SET revoked_at = ? WHERE token_hash = ? AND revoked_at = ''`,
		formatTS(now), tokenHash); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}
