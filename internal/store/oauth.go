package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// OAuthClient is a registered OAuth client (public client, PKCE only).
type OAuthClient struct {
	ClientID     string   `json:"client_id"`
	Name         string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
	CreatedAt    string   `json:"created_at"`
}

// Grant is the user's consent for one client and a set of wire scopes.
type Grant struct {
	ID        string `json:"id"`
	ClientID  string `json:"client_id"`
	UserID    string `json:"user_id,omitempty"`
	Scopes    string `json:"scopes"`
	Label     string `json:"label,omitempty"`
	CreatedAt string `json:"created_at"`
	RevokedAt string `json:"revoked_at,omitempty"`
}

// AuthCode is a one-time authorization code. Only the hash is stored.
type AuthCode struct {
	CodeHash      string
	ClientID      string
	GrantID       string
	Scopes        string
	RedirectURI   string
	CodeChallenge string
	Nonce         string
	ExpiresAt     time.Time
	UsedAt        string
}

// RefreshToken is an opaque refresh token record. Only the hash is stored.
type RefreshToken struct {
	TokenHash string
	GrantID   string
	ClientID  string
	ExpiresAt time.Time
	CreatedAt time.Time
	RevokedAt string
}

// ErrNotFound is returned when an OAuth record does not exist.
var ErrNotFound = errors.New("not found")

// CreateOAuthClient registers a client.
func (s *Store) CreateOAuthClient(ctx context.Context, c OAuthClient) error {
	uris, err := json.Marshal(c.RedirectURIs)
	if err != nil {
		return fmt.Errorf("redirect uris: %w", err)
	}
	if c.CreatedAt == "" {
		c.CreatedAt = formatTS(time.Now())
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO oauth_clients(client_id, name, redirect_uris, created_at) VALUES (?, ?, ?, ?)`,
		c.ClientID, c.Name, string(uris), c.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert client: %w", err)
	}
	return nil
}

// GetOAuthClient returns the client with the given id.
func (s *Store) GetOAuthClient(ctx context.Context, clientID string) (OAuthClient, error) {
	var c OAuthClient
	var uris string
	err := s.db.QueryRowContext(ctx,
		`SELECT client_id, name, redirect_uris, created_at FROM oauth_clients WHERE client_id = ?`, clientID).
		Scan(&c.ClientID, &c.Name, &uris, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return OAuthClient{}, ErrNotFound
	}
	if err != nil {
		return OAuthClient{}, fmt.Errorf("get client: %w", err)
	}
	if err := json.Unmarshal([]byte(uris), &c.RedirectURIs); err != nil {
		return OAuthClient{}, fmt.Errorf("client redirect uris: %w", err)
	}
	return c, nil
}

// CreateGrant records a consent decision.
func (s *Store) CreateGrant(ctx context.Context, g Grant) error {
	if g.CreatedAt == "" {
		g.CreatedAt = formatTS(time.Now())
	}
	if g.UserID == "" {
		g.UserID = "usr_local"
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oauth_grants(id, client_id, user_id, scopes, label, created_at, revoked_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		g.ID, g.ClientID, g.UserID, g.Scopes, g.Label, g.CreatedAt, g.RevokedAt)
	if err != nil {
		return fmt.Errorf("insert grant: %w", err)
	}
	return nil
}

// GetGrant returns the grant with the given id.
func (s *Store) GetGrant(ctx context.Context, id string) (Grant, error) {
	var g Grant
	err := s.db.QueryRowContext(ctx,
		`SELECT id, client_id, user_id, scopes, label, created_at, revoked_at FROM oauth_grants WHERE id = ?`, id).
		Scan(&g.ID, &g.ClientID, &g.UserID, &g.Scopes, &g.Label, &g.CreatedAt, &g.RevokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Grant{}, ErrNotFound
	}
	if err != nil {
		return Grant{}, fmt.Errorf("get grant: %w", err)
	}
	return g, nil
}

// ListGrants returns all grants, newest first.
func (s *Store) ListGrants(ctx context.Context) ([]Grant, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, client_id, user_id, scopes, label, created_at, revoked_at FROM oauth_grants ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("list grants: %w", err)
	}
	defer rows.Close()
	out := []Grant{}
	for rows.Next() {
		var g Grant
		if err := rows.Scan(&g.ID, &g.ClientID, &g.UserID, &g.Scopes, &g.Label, &g.CreatedAt, &g.RevokedAt); err != nil {
			return nil, fmt.Errorf("scan grant: %w", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("grant rows: %w", err)
	}
	return out, nil
}

// RevokeGrant marks a grant revoked. It reports whether an active grant was
// revoked; revoking an already revoked grant is a no-op.
func (s *Store) RevokeGrant(ctx context.Context, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE oauth_grants SET revoked_at = ? WHERE id = ? AND revoked_at = ''`,
		formatTS(time.Now()), id)
	if err != nil {
		return false, fmt.Errorf("revoke grant: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// CreateAuthCode stores a one-time authorization code hash.
func (s *Store) CreateAuthCode(ctx context.Context, c AuthCode) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oauth_codes(code_hash, client_id, grant_id, scopes, redirect_uri, code_challenge, nonce, expires_at, used_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.CodeHash, c.ClientID, c.GrantID, c.Scopes, c.RedirectURI, c.CodeChallenge, c.Nonce, formatTS(c.ExpiresAt), c.UsedAt)
	if err != nil {
		return fmt.Errorf("insert auth code: %w", err)
	}
	return nil
}

// ConsumeAuthCode atomically validates and marks a code used, returning it.
// The code must be unexpired, unused, and match clientID, redirectURI and the
// expected S256 challenge. Any failure leaves the code unconsumed.
func (s *Store) ConsumeAuthCode(ctx context.Context, codeHash, clientID, redirectURI, challenge string, now time.Time) (AuthCode, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AuthCode{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck
	var c AuthCode
	var exp string
	err = tx.QueryRowContext(ctx,
		`SELECT code_hash, client_id, grant_id, scopes, redirect_uri, code_challenge, nonce, expires_at, used_at
		 FROM oauth_codes WHERE code_hash = ?`, codeHash).
		Scan(&c.CodeHash, &c.ClientID, &c.GrantID, &c.Scopes, &c.RedirectURI, &c.CodeChallenge, &c.Nonce, &exp, &c.UsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AuthCode{}, ErrNotFound
	}
	if err != nil {
		return AuthCode{}, fmt.Errorf("get auth code: %w", err)
	}
	if c.UsedAt != "" {
		return AuthCode{}, errors.New("auth code already used")
	}
	c.ExpiresAt, err = parseTS(exp)
	if err != nil {
		return AuthCode{}, fmt.Errorf("auth code expiry: %w", err)
	}
	if !c.ExpiresAt.After(now) {
		return AuthCode{}, errors.New("auth code expired")
	}
	if clientID != "" && c.ClientID != clientID {
		return AuthCode{}, errors.New("auth code was issued to another client")
	}
	if redirectURI != "" && c.RedirectURI != redirectURI {
		return AuthCode{}, errors.New("auth code redirect uri mismatch")
	}
	if challenge == "" || c.CodeChallenge != challenge {
		return AuthCode{}, errors.New("pkce verification failed")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE oauth_codes SET used_at = ? WHERE code_hash = ?`, formatTS(now), codeHash); err != nil {
		return AuthCode{}, fmt.Errorf("use auth code: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return AuthCode{}, fmt.Errorf("commit: %w", err)
	}
	return c, nil
}

// GetRefreshToken returns a refresh token record without consuming it.
func (s *Store) GetRefreshToken(ctx context.Context, tokenHash string) (RefreshToken, error) {
	var t RefreshToken
	var exp, created string
	err := s.db.QueryRowContext(ctx,
		`SELECT token_hash, grant_id, client_id, expires_at, created_at, revoked_at
		 FROM oauth_refresh_tokens WHERE token_hash = ?`, tokenHash).
		Scan(&t.TokenHash, &t.GrantID, &t.ClientID, &exp, &created, &t.RevokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return RefreshToken{}, ErrNotFound
	}
	if err != nil {
		return RefreshToken{}, fmt.Errorf("get refresh token: %w", err)
	}
	t.ExpiresAt, err = parseTS(exp)
	if err != nil {
		return RefreshToken{}, fmt.Errorf("refresh token expiry: %w", err)
	}
	t.CreatedAt, err = parseTS(created)
	if err != nil {
		return RefreshToken{}, fmt.Errorf("refresh token created: %w", err)
	}
	return t, nil
}

// CreateRefreshToken stores the hash of a refresh token.
func (s *Store) CreateRefreshToken(ctx context.Context, tokenHash, grantID, clientID string, expiresAt, now time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oauth_refresh_tokens(token_hash, grant_id, client_id, expires_at, created_at, revoked_at)
		 VALUES (?, ?, ?, ?, ?, '')`,
		tokenHash, grantID, clientID, formatTS(expiresAt), formatTS(now))
	if err != nil {
		return fmt.Errorf("insert refresh token: %w", err)
	}
	return nil
}

// RotateRefreshToken consumes oldHash and stores newHash in one transaction.
// The old token must exist, be unrevoked and unexpired.
func (s *Store) RotateRefreshToken(ctx context.Context, oldHash, newHash string, newExpires, now time.Time) (RefreshToken, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RefreshToken{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck
	var t RefreshToken
	var exp, created string
	err = tx.QueryRowContext(ctx,
		`SELECT token_hash, grant_id, client_id, expires_at, created_at, revoked_at
		 FROM oauth_refresh_tokens WHERE token_hash = ?`, oldHash).
		Scan(&t.TokenHash, &t.GrantID, &t.ClientID, &exp, &created, &t.RevokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return RefreshToken{}, ErrNotFound
	}
	if err != nil {
		return RefreshToken{}, fmt.Errorf("get refresh token: %w", err)
	}
	if t.RevokedAt != "" {
		return RefreshToken{}, errors.New("refresh token revoked")
	}
	t.ExpiresAt, err = parseTS(exp)
	if err != nil {
		return RefreshToken{}, fmt.Errorf("refresh token expiry: %w", err)
	}
	t.CreatedAt, err = parseTS(created)
	if err != nil {
		return RefreshToken{}, fmt.Errorf("refresh token created: %w", err)
	}
	if !t.ExpiresAt.After(now) {
		return RefreshToken{}, errors.New("refresh token expired")
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO oauth_refresh_tokens(token_hash, grant_id, client_id, expires_at, created_at, revoked_at)
		 VALUES (?, ?, ?, ?, ?, '')`,
		newHash, t.GrantID, t.ClientID, formatTS(newExpires), formatTS(now)); err != nil {
		return RefreshToken{}, fmt.Errorf("insert rotated refresh token: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE oauth_refresh_tokens SET revoked_at = ? WHERE token_hash = ?`, formatTS(now), oldHash); err != nil {
		return RefreshToken{}, fmt.Errorf("revoke old refresh token: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return RefreshToken{}, fmt.Errorf("commit: %w", err)
	}
	return t, nil
}

// RevokeRefreshToken marks a refresh token revoked and returns its grant id.
func (s *Store) RevokeRefreshToken(ctx context.Context, tokenHash string) (string, error) {
	var grantID string
	err := s.db.QueryRowContext(ctx, `SELECT grant_id FROM oauth_refresh_tokens WHERE token_hash = ?`, tokenHash).Scan(&grantID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("get refresh token: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE oauth_refresh_tokens SET revoked_at = ? WHERE token_hash = ? AND revoked_at = ''`,
		formatTS(time.Now()), tokenHash); err != nil {
		return "", fmt.Errorf("revoke refresh token: %w", err)
	}
	return grantID, nil
}

// CreateAccessToken records an access token jti so it can be revoked before
// it expires.
func (s *Store) CreateAccessToken(ctx context.Context, jti, grantID, clientID string, expiresAt, now time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oauth_access_tokens(jti, grant_id, client_id, expires_at, created_at, revoked_at)
		 VALUES (?, ?, ?, ?, ?, '')`,
		jti, grantID, clientID, formatTS(expiresAt), formatTS(now))
	if err != nil {
		return fmt.Errorf("insert access token: %w", err)
	}
	return nil
}

// AccessTokenGrant returns the grant id for a live access token: the token must
// exist, be unrevoked and unexpired, and its grant must be unrevoked. An error
// means the token is not usable.
func (s *Store) AccessTokenGrant(ctx context.Context, jti string, now time.Time) (string, error) {
	var grantID, revoked, expires, grantRevoked string
	err := s.db.QueryRowContext(ctx,
		`SELECT a.grant_id, a.revoked_at, a.expires_at, g.revoked_at
		 FROM oauth_access_tokens a JOIN oauth_grants g ON g.id = a.grant_id WHERE a.jti = ?`, jti).
		Scan(&grantID, &revoked, &expires, &grantRevoked)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("get access token: %w", err)
	}
	if revoked != "" || grantRevoked != "" {
		return "", errors.New("access token revoked")
	}
	exp, err := parseTS(expires)
	if err != nil {
		return "", fmt.Errorf("access token expiry: %w", err)
	}
	if !exp.After(now) {
		return "", errors.New("access token expired")
	}
	return grantID, nil
}

// RevokeAccessToken marks an access token jti revoked.
func (s *Store) RevokeAccessToken(ctx context.Context, jti string) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE oauth_access_tokens SET revoked_at = ? WHERE jti = ? AND revoked_at = ''`,
		formatTS(time.Now()), jti); err != nil {
		return fmt.Errorf("revoke access token: %w", err)
	}
	return nil
}
