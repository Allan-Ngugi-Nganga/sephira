// Package pgstore is the Postgres backend for the hosted store surface.
// Control tables (accounts, sessions, OAuth) live unscoped; every data table
// carries account_id and is protected by row-level security
// (FORCE ROW LEVEL SECURITY, policy on current_setting('sephira.account_id')).
// Data stores are obtained per account with ForAccount, whose pool sets that
// setting on every connection — so a query can never read another account's
// rows even if the caller forgets a WHERE clause.
package pgstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

var _ store.Data = (*Store)(nil)
var _ store.Control = (*Store)(nil)

// Store is a Postgres handle. A handle opened with Open is the control store;
// a handle from ForAccount is scoped by RLS to one account for data methods.
type Store struct {
	pool    *pgxpool.Pool
	account string
}

// Open connects to Postgres for control-plane use (accounts, sessions, OAuth).
func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := openPool(ctx, dsn, "")
	if err != nil {
		return nil, err
	}
	return &Store{pool: pool}, nil
}

// ForAccount returns a data store whose connections are pinned to accountID
// through the sephira.account_id setting that the RLS policies check.
func (s *Store) ForAccount(ctx context.Context, accountID string) (*Store, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return nil, errors.New("account id is required")
	}
	if s.account == accountID {
		return s, nil
	}
	cfg := s.pool.Config().Copy()
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, `SELECT set_config('sephira.account_id', $1, false)`, accountID)
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open account pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping account pool: %w", err)
	}
	return &Store{pool: pool, account: accountID}, nil
}

// Account returns the account id this handle is pinned to ("" for control).
func (s *Store) Account() string { return s.account }

func openPool(ctx context.Context, dsn, account string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}
	if account != "" {
		acct := account
		cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
			_, err := c.Exec(ctx, `SELECT set_config('sephira.account_id', $1, false)`, acct)
			return err
		}
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	return pool, nil
}

// Close closes the handle's pool.
func (s *Store) Close() { s.pool.Close() }

func (s *Store) dataCtx() (string, error) {
	if s.account == "" {
		return "", errors.New("pgstore: data method called on the control store (use ForAccount)")
	}
	return s.account, nil
}

func formatTS(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func parseTS(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

func randomID(prefix string) (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}

// ---- shared scanning helpers -------------------------------------------------

type rowScanner interface{ Scan(dest ...any) error }

type pgxRow struct{ row pgx.Row }

func (r pgxRow) Scan(dest ...any) error { return r.row.Scan(dest...) }

func scanEpisode(r rowScanner) (store.Episode, error) {
	var e store.Episode
	var ts string
	if err := r.Scan(&e.ID, &e.Source, &e.Role, &ts, &e.Text, &e.ConversationID, &e.Project, &e.Scope); err != nil {
		return store.Episode{}, err
	}
	var err error
	if e.TS, err = parseTS(ts); err != nil {
		return store.Episode{}, fmt.Errorf("episode ts: %w", err)
	}
	return e, nil
}

const factColumns = `id, claim, scope, source_episode_id, valid_from, superseded_by, status, key, rev, evidence_quote`

func scanFact(r rowScanner) (store.Fact, error) {
	var f store.Fact
	err := r.Scan(&f.ID, &f.Claim, &f.Scope, &f.SourceEpisodeID, &f.ValidFrom, &f.SupersededBy, &f.Status, &f.Key, &f.Rev, &f.EvidenceQuote)
	return f, err
}

func scanBoundary(r rowScanner) (store.Boundary, error) {
	var b store.Boundary
	err := r.Scan(&b.ID, &b.Rule, &b.Scope, &b.CreatedAt, &b.RevokedAt)
	return b, err
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "SQLSTATE 23505")
}

func absFloat(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func cosine(a, b []float32) float64 {
	var dot, na, nb float64
	for i := 0; i < len(a) && i < len(b); i++ {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}
