// Package store owns the local SQLite database: schema, migrations, and
// episode reads/writes. Episodes are immutable and append-only.
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store is a handle to the local Tether database.
type Store struct {
	db   *sql.DB
	path string
}

// Episode is one immutable message from an agent conversation.
type Episode struct {
	ID             string    `json:"id"`
	Source         string    `json:"source"`
	Role           string    `json:"role"`
	TS             time.Time `json:"ts"`
	Text           string    `json:"text"`
	ConversationID string    `json:"conversation_id"`
	Project        string    `json:"project"`
}

// Hit is one search result. Score is in (0, 1] and only comparable within a
// single response.
type Hit struct {
	EpisodeID string  `json:"episode_id"`
	FactID    string  `json:"fact_id,omitempty"`
	Text      string  `json:"text"`
	Source    string  `json:"source"`
	Role      string  `json:"role"`
	TS        string  `json:"ts"`
	Score     float64 `json:"score"`
}

// DefaultPath returns the database path: TETHER_DB if set, otherwise
// ~/.local/share/tether/tether.db.
func DefaultPath() (string, error) {
	if p := os.Getenv("TETHER_DB"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".local", "share", "tether", "tether.db"), nil
}

// Open opens (creating if needed) the database at path and applies migrations.
func Open(ctx context.Context, path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	// One connection keeps SQLite writes serialised and avoids busy errors.
	db.SetMaxOpenConns(1)
	for _, p := range []string{
		`PRAGMA busy_timeout = 5000`,
		`PRAGMA journal_mode = WAL`,
		`PRAGMA foreign_keys = ON`,
	} {
		if _, err := db.ExecContext(ctx, p); err != nil {
			db.Close()
			return nil, fmt.Errorf("pragma: %w", err)
		}
	}
	s := &Store{db: db, path: path}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Path returns the database file path.
func (s *Store) Path() string { return s.path }

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("migrations table: %w", err)
	}
	var current int
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return fmt.Errorf("migration version: %w", err)
	}
	for i, stmts := range migrations {
		version := i + 1
		if version <= current {
			continue
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", version, err)
		}
		for _, stmt := range stmts {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				tx.Rollback()
				return fmt.Errorf("migration %d: %w", version, err)
			}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)`,
			version, time.Now().UTC().Format(time.RFC3339)); err != nil {
			tx.Rollback()
			return fmt.Errorf("record migration %d: %w", version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", version, err)
		}
	}
	return nil
}

// migrations is an ordered list of schema versions; each version is a list of
// statements applied in one transaction.
var migrations = [][]string{
	{ // v1: episodes + FTS5 index kept in sync by triggers
		`CREATE TABLE IF NOT EXISTS episodes (
			id TEXT PRIMARY KEY,
			source TEXT NOT NULL,
			role TEXT NOT NULL,
			ts TEXT NOT NULL,
			text TEXT NOT NULL,
			conversation_id TEXT NOT NULL DEFAULT '',
			project TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS episodes_ts_idx ON episodes(ts)`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS episodes_fts USING fts5(
			text,
			source UNINDEXED,
			role UNINDEXED,
			ts UNINDEXED
		)`,
		`CREATE TRIGGER IF NOT EXISTS episodes_ai AFTER INSERT ON episodes BEGIN
			INSERT INTO episodes_fts(rowid, text, source, role, ts)
			VALUES (new.rowid, new.text, new.source, new.role, new.ts);
		END`,
		`CREATE TRIGGER IF NOT EXISTS episodes_ad AFTER DELETE ON episodes BEGIN
			DELETE FROM episodes_fts WHERE rowid = old.rowid;
		END`,
		`CREATE TRIGGER IF NOT EXISTS episodes_au AFTER UPDATE ON episodes BEGIN
			DELETE FROM episodes_fts WHERE rowid = old.rowid;
			INSERT INTO episodes_fts(rowid, text, source, role, ts)
			VALUES (new.rowid, new.text, new.source, new.role, new.ts);
		END`,
	},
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

// episodeID derives a stable id from the episode's content, so re-capturing the
// same message is idempotent.
func episodeID(e Episode) string {
	h := sha256.New()
	for _, part := range []string{e.Source, e.Role, formatTS(e.TS), e.ConversationID, e.Project, e.Text} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return "e_" + hex.EncodeToString(h.Sum(nil))[:16]
}

// AddEpisode appends an episode. If ID is empty it is derived from the content;
// duplicates are ignored and the stored episode is returned.
func (s *Store) AddEpisode(ctx context.Context, e Episode) (Episode, error) {
	if strings.TrimSpace(e.Source) == "" || strings.TrimSpace(e.Role) == "" {
		return Episode{}, errors.New("episode source and role are required")
	}
	if e.TS.IsZero() {
		e.TS = time.Now().UTC()
	}
	e.TS = e.TS.UTC()
	if e.ID == "" {
		e.ID = episodeID(e)
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO episodes(id, source, role, ts, text, conversation_id, project)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.Source, e.Role, formatTS(e.TS), e.Text, e.ConversationID, e.Project)
	if err != nil {
		return Episode{}, fmt.Errorf("insert episode: %w", err)
	}
	return e, nil
}

// GetEpisode returns the episode with the given id.
func (s *Store) GetEpisode(ctx context.Context, id string) (Episode, error) {
	var e Episode
	var ts string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, source, role, ts, text, conversation_id, project FROM episodes WHERE id = ?`, id).
		Scan(&e.ID, &e.Source, &e.Role, &ts, &e.Text, &e.ConversationID, &e.Project)
	if err != nil {
		return Episode{}, err
	}
	e.TS, err = parseTS(ts)
	if err != nil {
		return Episode{}, fmt.Errorf("episode ts: %w", err)
	}
	return e, nil
}

// Search runs a full-text search. limit is clamped to 1..20. since and until
// bound ts inclusively when non-zero. A query with no tokens returns no hits
// and no error. The boolean reports whether limit cut the result set.
func (s *Store) Search(ctx context.Context, query string, limit int, since, until time.Time) ([]Hit, bool, error) {
	if limit <= 0 {
		limit = 5
	}
	if limit > 20 {
		limit = 20
	}
	match := BuildFTSQuery(query)
	if match == "" {
		return []Hit{}, false, nil
	}
	var sb strings.Builder
	sb.WriteString(`SELECT e.id, e.text, e.source, e.role, e.ts, bm25(episodes_fts) AS rank
		FROM episodes_fts JOIN episodes e ON e.rowid = episodes_fts.rowid
		WHERE episodes_fts MATCH ?`)
	args := []any{match}
	if !since.IsZero() {
		sb.WriteString(` AND e.ts >= ?`)
		args = append(args, formatTS(since))
	}
	if !until.IsZero() {
		sb.WriteString(` AND e.ts <= ?`)
		args = append(args, formatTS(until))
	}
	sb.WriteString(` ORDER BY rank LIMIT ?`)
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, false, fmt.Errorf("search: %w", err)
	}
	defer rows.Close()

	hits := []Hit{}
	truncated := false
	for rows.Next() {
		if len(hits) == limit {
			truncated = true
			break
		}
		var h Hit
		var raw float64
		if err := rows.Scan(&h.EpisodeID, &h.Text, &h.Source, &h.Role, &h.TS, &raw); err != nil {
			return nil, false, fmt.Errorf("scan hit: %w", err)
		}
		// bm25 is lower-is-better and typically negative; map it into (0, 1].
		h.Score = 1.0 / (1.0 + absFloat(raw))
		hits = append(hits, h)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("search rows: %w", err)
	}
	return hits, truncated, nil
}

func absFloat(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}
