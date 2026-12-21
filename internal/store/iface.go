package store

import (
	"context"
	"time"
)

// Data is the per-account data surface used by the MCP server and the HTTP
// API. *Store (SQLite) implements it; the Postgres backend implements it per
// account with row-level security.
type Data interface {
	Search(ctx context.Context, query string, limit int, since, until time.Time, scopes []string) ([]Hit, bool, error)
	SearchHybrid(ctx context.Context, query string, qvec []float32, model string, limit int, since, until time.Time, scopes []string) ([]Hit, error)
	GetEpisode(ctx context.Context, id string) (Episode, error)
	ListFacts(ctx context.Context, scope string, limit int) ([]Fact, error)
	ActiveFactByKey(ctx context.Context, scope, key string) (Fact, bool, error)
	AddProposal(ctx context.Context, p Proposal) (Proposal, error)
	FactValidity(ctx context.Context, f Fact) (string, error)
	CommitsForEpisode(ctx context.Context, episodeID string) ([]Commit, error)
	ActiveBoundariesFor(ctx context.Context, scope string) ([]Boundary, error)
	RecentEpisodes(ctx context.Context, scope string, limit int) ([]Episode, error)
	AppendAudit(ctx context.Context, e AuditEntry) error
	ListAudit(ctx context.Context, limit int) ([]AuditEntry, error)
	ImportEpisode(ctx context.Context, e Episode) (bool, error)
	ImportFact(ctx context.Context, f Fact) (bool, error)
	ImportBoundary(ctx context.Context, b Boundary) (bool, error)
	ApplyTombstones(ctx context.Context, tombs []Tombstone) (int, error)
}

// Control is the control-plane surface: accounts, sessions and the OAuth
// tables. Both backends implement it in a shared, un-scoped database.
type Control interface {
	CreateAccount(ctx context.Context, acct Account) (Account, error)
	GetAccount(ctx context.Context, id string) (Account, error)
	GetAccountByEmail(ctx context.Context, email string) (Account, error)
	CreateSession(ctx context.Context, tokenHash, accountID string, now time.Time, ttl time.Duration) error
	SessionAccount(ctx context.Context, tokenHash string, now time.Time) (string, error)
	RevokeSession(ctx context.Context, tokenHash string, now time.Time) error
	CreateOAuthClient(ctx context.Context, c OAuthClient) error
	GetOAuthClient(ctx context.Context, clientID string) (OAuthClient, error)
	CreateGrant(ctx context.Context, g Grant) error
	GetGrant(ctx context.Context, id string) (Grant, error)
	RevokeGrant(ctx context.Context, id string) (bool, error)
	CreateAuthCode(ctx context.Context, c AuthCode) error
	ConsumeAuthCode(ctx context.Context, codeHash, clientID, redirectURI, challenge string, now time.Time) (AuthCode, error)
	GetRefreshToken(ctx context.Context, tokenHash string) (RefreshToken, error)
	CreateRefreshToken(ctx context.Context, tokenHash, grantID, clientID string, expiresAt, now time.Time) error
	RotateRefreshToken(ctx context.Context, oldHash, newHash string, newExpires, now time.Time) (RefreshToken, error)
	RevokeRefreshToken(ctx context.Context, tokenHash string) (string, error)
	CreateAccessToken(ctx context.Context, jti, grantID, clientID string, expiresAt, now time.Time) error
	AccessTokenGrant(ctx context.Context, jti string, now time.Time) (string, error)
	RevokeAccessToken(ctx context.Context, jti string) error
}
