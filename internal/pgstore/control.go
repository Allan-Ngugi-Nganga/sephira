package pgstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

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

const accountColumns = `id, email, name, password_hash, created_at`

func scanAccount(r rowScanner) (store.Account, error) {
	var a store.Account
	err := r.Scan(&a.ID, &a.Email, &a.Name, &a.PasswordHash, &a.CreatedAt)
	return a, err
}

// CreateAccount stores a new account with an already-hashed password.
func (s *Store) CreateAccount(ctx context.Context, acct store.Account) (store.Account, error) {
	acct.Email = store.NormalizeEmail(acct.Email)
	acct.Name = strings.TrimSpace(acct.Name)
	if !validEmail(acct.Email) {
		return store.Account{}, errors.New("invalid email address")
	}
	if acct.PasswordHash == "" {
		return store.Account{}, errors.New("password hash is required")
	}
	if utf8.RuneCountInString(acct.Name) > 80 {
		acct.Name = string([]rune(acct.Name)[:80])
	}
	if acct.ID == "" {
		id, err := randomID("usr_")
		if err != nil {
			return store.Account{}, err
		}
		acct.ID = id
	}
	if acct.CreatedAt == "" {
		acct.CreatedAt = formatTS(time.Now())
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO accounts(id, email, name, password_hash, created_at) VALUES ($1,$2,$3,$4,$5)`,
		acct.ID, acct.Email, acct.Name, acct.PasswordHash, acct.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return store.Account{}, store.ErrEmailTaken
		}
		return store.Account{}, fmt.Errorf("insert account: %w", err)
	}
	return acct, nil
}

// GetAccount returns the account with the given id.
func (s *Store) GetAccount(ctx context.Context, id string) (store.Account, error) {
	a, err := scanAccount(pgxRow{s.pool.QueryRow(ctx, `SELECT `+accountColumns+` FROM accounts WHERE id = $1`, id)})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Account{}, store.ErrNotFound
	}
	if err != nil {
		return store.Account{}, fmt.Errorf("get account: %w", err)
	}
	return a, nil
}

// GetAccountByEmail returns the account with the given email (case-insensitive).
func (s *Store) GetAccountByEmail(ctx context.Context, email string) (store.Account, error) {
	a, err := scanAccount(pgxRow{s.pool.QueryRow(ctx, `SELECT `+accountColumns+` FROM accounts WHERE email = $1`, store.NormalizeEmail(email))})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Account{}, store.ErrNotFound
	}
	if err != nil {
		return store.Account{}, fmt.Errorf("get account: %w", err)
	}
	return a, nil
}

// CreateSession stores the hash of a session token for an account.
func (s *Store) CreateSession(ctx context.Context, tokenHash, accountID string, now time.Time, ttl time.Duration) error {
	if tokenHash == "" || accountID == "" {
		return errors.New("session hash and account id are required")
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO sessions(token_hash, account_id, created_at, expires_at, revoked_at) VALUES ($1,$2,$3,$4,'')`,
		tokenHash, accountID, formatTS(now), formatTS(now.Add(ttl)))
	if err != nil {
		return fmt.Errorf("insert session: %w", err)
	}
	return nil
}

// SessionAccount returns the account id for a live session token hash.
func (s *Store) SessionAccount(ctx context.Context, tokenHash string, now time.Time) (string, error) {
	var accountID, exp, revoked string
	err := s.pool.QueryRow(ctx, `SELECT account_id, expires_at, revoked_at FROM sessions WHERE token_hash = $1`, tokenHash).
		Scan(&accountID, &exp, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", store.ErrSessionInvalid
	}
	if err != nil {
		return "", fmt.Errorf("get session: %w", err)
	}
	if revoked != "" {
		return "", store.ErrSessionInvalid
	}
	expiresAt, err := parseTS(exp)
	if err != nil {
		return "", fmt.Errorf("session expiry: %w", err)
	}
	if !expiresAt.After(now) {
		return "", store.ErrSessionInvalid
	}
	return accountID, nil
}

// RevokeSession marks a session revoked. Unknown tokens are ignored.
func (s *Store) RevokeSession(ctx context.Context, tokenHash string, now time.Time) error {
	if _, err := s.pool.Exec(ctx, `UPDATE sessions SET revoked_at = $1 WHERE token_hash = $2 AND revoked_at = ''`, formatTS(now), tokenHash); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

// CreateOAuthClient registers a client.
func (s *Store) CreateOAuthClient(ctx context.Context, c store.OAuthClient) error {
	uris, err := json.Marshal(c.RedirectURIs)
	if err != nil {
		return fmt.Errorf("redirect uris: %w", err)
	}
	if c.CreatedAt == "" {
		c.CreatedAt = formatTS(time.Now())
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO oauth_clients(client_id, name, redirect_uris, created_at) VALUES ($1,$2,$3,$4)`,
		c.ClientID, c.Name, string(uris), c.CreatedAt); err != nil {
		return fmt.Errorf("insert client: %w", err)
	}
	return nil
}

// GetOAuthClient returns the client with the given id.
func (s *Store) GetOAuthClient(ctx context.Context, clientID string) (store.OAuthClient, error) {
	var c store.OAuthClient
	var uris string
	err := s.pool.QueryRow(ctx, `SELECT client_id, name, redirect_uris, created_at FROM oauth_clients WHERE client_id = $1`, clientID).
		Scan(&c.ClientID, &c.Name, &uris, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.OAuthClient{}, store.ErrNotFound
	}
	if err != nil {
		return store.OAuthClient{}, fmt.Errorf("get client: %w", err)
	}
	if err := json.Unmarshal([]byte(uris), &c.RedirectURIs); err != nil {
		return store.OAuthClient{}, fmt.Errorf("client redirect uris: %w", err)
	}
	return c, nil
}

// CreateGrant records a consent decision.
func (s *Store) CreateGrant(ctx context.Context, g store.Grant) error {
	if g.CreatedAt == "" {
		g.CreatedAt = formatTS(time.Now())
	}
	if g.UserID == "" {
		g.UserID = "usr_local"
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO oauth_grants(id, client_id, user_id, scopes, label, created_at, revoked_at) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		g.ID, g.ClientID, g.UserID, g.Scopes, g.Label, g.CreatedAt, g.RevokedAt); err != nil {
		return fmt.Errorf("insert grant: %w", err)
	}
	return nil
}

// GetGrant returns the grant with the given id.
func (s *Store) GetGrant(ctx context.Context, id string) (store.Grant, error) {
	var g store.Grant
	err := s.pool.QueryRow(ctx, `SELECT id, client_id, user_id, scopes, label, created_at, revoked_at FROM oauth_grants WHERE id = $1`, id).
		Scan(&g.ID, &g.ClientID, &g.UserID, &g.Scopes, &g.Label, &g.CreatedAt, &g.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Grant{}, store.ErrNotFound
	}
	if err != nil {
		return store.Grant{}, fmt.Errorf("get grant: %w", err)
	}
	return g, nil
}

// RevokeGrant marks a grant revoked.
func (s *Store) RevokeGrant(ctx context.Context, id string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE oauth_grants SET revoked_at = $1 WHERE id = $2 AND revoked_at = ''`, formatTS(time.Now()), id)
	if err != nil {
		return false, fmt.Errorf("revoke grant: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// CreateAuthCode stores a one-time authorization code hash.
func (s *Store) CreateAuthCode(ctx context.Context, c store.AuthCode) error {
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO oauth_codes(code_hash, client_id, grant_id, scopes, redirect_uri, code_challenge, nonce, expires_at, used_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		c.CodeHash, c.ClientID, c.GrantID, c.Scopes, c.RedirectURI, c.CodeChallenge, c.Nonce, formatTS(c.ExpiresAt), c.UsedAt); err != nil {
		return fmt.Errorf("insert auth code: %w", err)
	}
	return nil
}

// ConsumeAuthCode atomically validates and marks a code used.
func (s *Store) ConsumeAuthCode(ctx context.Context, codeHash, clientID, redirectURI, challenge string, now time.Time) (store.AuthCode, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return store.AuthCode{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var c store.AuthCode
	var exp string
	err = tx.QueryRow(ctx,
		`SELECT code_hash, client_id, grant_id, scopes, redirect_uri, code_challenge, nonce, expires_at, used_at
		 FROM oauth_codes WHERE code_hash = $1 FOR UPDATE`, codeHash).
		Scan(&c.CodeHash, &c.ClientID, &c.GrantID, &c.Scopes, &c.RedirectURI, &c.CodeChallenge, &c.Nonce, &exp, &c.UsedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.AuthCode{}, store.ErrNotFound
	}
	if err != nil {
		return store.AuthCode{}, fmt.Errorf("get auth code: %w", err)
	}
	if c.UsedAt != "" {
		return store.AuthCode{}, errors.New("auth code already used")
	}
	c.ExpiresAt, err = parseTS(exp)
	if err != nil {
		return store.AuthCode{}, fmt.Errorf("auth code expiry: %w", err)
	}
	if !c.ExpiresAt.After(now) {
		return store.AuthCode{}, errors.New("auth code expired")
	}
	if clientID != "" && c.ClientID != clientID {
		return store.AuthCode{}, errors.New("auth code was issued to another client")
	}
	if redirectURI != "" && c.RedirectURI != redirectURI {
		return store.AuthCode{}, errors.New("auth code redirect uri mismatch")
	}
	if challenge == "" || c.CodeChallenge != challenge {
		return store.AuthCode{}, errors.New("pkce verification failed")
	}
	if _, err := tx.Exec(ctx, `UPDATE oauth_codes SET used_at = $1 WHERE code_hash = $2`, formatTS(now), codeHash); err != nil {
		return store.AuthCode{}, fmt.Errorf("use auth code: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return store.AuthCode{}, fmt.Errorf("commit: %w", err)
	}
	return c, nil
}

// GetRefreshToken returns a refresh token record without consuming it.
func (s *Store) GetRefreshToken(ctx context.Context, tokenHash string) (store.RefreshToken, error) {
	var t store.RefreshToken
	var exp, created string
	err := s.pool.QueryRow(ctx,
		`SELECT token_hash, grant_id, client_id, expires_at, created_at, revoked_at FROM oauth_refresh_tokens WHERE token_hash = $1`, tokenHash).
		Scan(&t.TokenHash, &t.GrantID, &t.ClientID, &exp, &created, &t.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.RefreshToken{}, store.ErrNotFound
	}
	if err != nil {
		return store.RefreshToken{}, fmt.Errorf("get refresh token: %w", err)
	}
	if t.ExpiresAt, err = parseTS(exp); err != nil {
		return store.RefreshToken{}, fmt.Errorf("refresh token expiry: %w", err)
	}
	if t.CreatedAt, err = parseTS(created); err != nil {
		return store.RefreshToken{}, fmt.Errorf("refresh token created: %w", err)
	}
	return t, nil
}

// CreateRefreshToken stores the hash of a refresh token.
func (s *Store) CreateRefreshToken(ctx context.Context, tokenHash, grantID, clientID string, expiresAt, now time.Time) error {
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO oauth_refresh_tokens(token_hash, grant_id, client_id, expires_at, created_at, revoked_at) VALUES ($1,$2,$3,$4,$5,'')`,
		tokenHash, grantID, clientID, formatTS(expiresAt), formatTS(now)); err != nil {
		return fmt.Errorf("insert refresh token: %w", err)
	}
	return nil
}

// RotateRefreshToken consumes oldHash and stores newHash in one transaction.
func (s *Store) RotateRefreshToken(ctx context.Context, oldHash, newHash string, newExpires, now time.Time) (store.RefreshToken, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return store.RefreshToken{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var t store.RefreshToken
	var exp, created string
	err = tx.QueryRow(ctx,
		`SELECT token_hash, grant_id, client_id, expires_at, created_at, revoked_at FROM oauth_refresh_tokens WHERE token_hash = $1 FOR UPDATE`, oldHash).
		Scan(&t.TokenHash, &t.GrantID, &t.ClientID, &exp, &created, &t.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.RefreshToken{}, store.ErrNotFound
	}
	if err != nil {
		return store.RefreshToken{}, fmt.Errorf("get refresh token: %w", err)
	}
	if t.RevokedAt != "" {
		return store.RefreshToken{}, errors.New("refresh token revoked")
	}
	if t.ExpiresAt, err = parseTS(exp); err != nil {
		return store.RefreshToken{}, fmt.Errorf("refresh token expiry: %w", err)
	}
	if t.CreatedAt, err = parseTS(created); err != nil {
		return store.RefreshToken{}, fmt.Errorf("refresh token created: %w", err)
	}
	if !t.ExpiresAt.After(now) {
		return store.RefreshToken{}, errors.New("refresh token expired")
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO oauth_refresh_tokens(token_hash, grant_id, client_id, expires_at, created_at, revoked_at) VALUES ($1,$2,$3,$4,$5,'')`,
		newHash, t.GrantID, t.ClientID, formatTS(newExpires), formatTS(now)); err != nil {
		return store.RefreshToken{}, fmt.Errorf("insert rotated refresh token: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE oauth_refresh_tokens SET revoked_at = $1 WHERE token_hash = $2`, formatTS(now), oldHash); err != nil {
		return store.RefreshToken{}, fmt.Errorf("revoke old refresh token: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return store.RefreshToken{}, fmt.Errorf("commit: %w", err)
	}
	return t, nil
}

// RevokeRefreshToken marks a refresh token revoked and returns its grant id.
func (s *Store) RevokeRefreshToken(ctx context.Context, tokenHash string) (string, error) {
	var grantID string
	err := s.pool.QueryRow(ctx, `SELECT grant_id FROM oauth_refresh_tokens WHERE token_hash = $1`, tokenHash).Scan(&grantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", store.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("get refresh token: %w", err)
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE oauth_refresh_tokens SET revoked_at = $1 WHERE token_hash = $2 AND revoked_at = ''`, formatTS(time.Now()), tokenHash); err != nil {
		return "", fmt.Errorf("revoke refresh token: %w", err)
	}
	return grantID, nil
}

// CreateAccessToken records an access token jti.
func (s *Store) CreateAccessToken(ctx context.Context, jti, grantID, clientID string, expiresAt, now time.Time) error {
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO oauth_access_tokens(jti, grant_id, client_id, expires_at, created_at, revoked_at) VALUES ($1,$2,$3,$4,$5,'')`,
		jti, grantID, clientID, formatTS(expiresAt), formatTS(now)); err != nil {
		return fmt.Errorf("insert access token: %w", err)
	}
	return nil
}

// AccessTokenGrant returns the grant id for a live access token.
func (s *Store) AccessTokenGrant(ctx context.Context, jti string, now time.Time) (string, error) {
	var grantID, revoked, expires, grantRevoked string
	err := s.pool.QueryRow(ctx,
		`SELECT a.grant_id, a.revoked_at, a.expires_at, g.revoked_at
		 FROM oauth_access_tokens a JOIN oauth_grants g ON g.id = a.grant_id WHERE a.jti = $1`, jti).
		Scan(&grantID, &revoked, &expires, &grantRevoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", store.ErrNotFound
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
	if _, err := s.pool.Exec(ctx, `UPDATE oauth_access_tokens SET revoked_at = $1 WHERE jti = $2 AND revoked_at = ''`, formatTS(time.Now()), jti); err != nil {
		return fmt.Errorf("revoke access token: %w", err)
	}
	return nil
}
