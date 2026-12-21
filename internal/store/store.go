// Package store owns the local SQLite database: schema, migrations, and
// episode reads/writes. Episodes are immutable and append-only.
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/redact"
)

// Store is a handle to the local Sephira database.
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
	Scope          string    `json:"scope"`
}

// Commit is a git commit linked to one or more episodes.
type Commit struct {
	Hash    string `json:"hash"`
	Repo    string `json:"repo"`
	TS      string `json:"ts"`
	Subject string `json:"subject"`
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
	Scope     string  `json:"scope"`
	Score     float64 `json:"score"`
}

// AuditEntry is one append-only row in the audit hash chain.
type AuditEntry struct {
	Seq         int64    `json:"seq"`
	TS          string   `json:"ts"`
	Actor       string   `json:"actor"`
	Action      string   `json:"action"`
	Scope       string   `json:"scope"`
	QueryHash   string   `json:"query_hash"`
	ResultIDs   []string `json:"result_ids"`
	ResultCount int      `json:"result_count"`
	PrevHash    string   `json:"prev_hash"`
	Hash        string   `json:"hash"`
}

// DefaultPath returns the database path: SEPHIRA_DB if set, otherwise
// ~/.local/share/sephira/sephira.db.
func DefaultPath() (string, error) {
	if p := os.Getenv("SEPHIRA_DB"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".local", "share", "sephira", "sephira.db"), nil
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
	if err := s.scrubSecrets(ctx); err != nil {
		return fmt.Errorf("scrub secrets: %w", err)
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
	{ // v2: append-only audit log with a hash chain
		`CREATE TABLE IF NOT EXISTS audit (
			seq INTEGER PRIMARY KEY AUTOINCREMENT,
			ts TEXT NOT NULL,
			actor TEXT NOT NULL,
			action TEXT NOT NULL,
			scope TEXT NOT NULL DEFAULT '',
			query_hash TEXT NOT NULL DEFAULT '',
			result_ids TEXT NOT NULL DEFAULT '[]',
			result_count INTEGER NOT NULL DEFAULT 0,
			prev_hash TEXT NOT NULL DEFAULT '',
			hash TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS audit_seq_idx ON audit(seq)`,
	},
	{ // v3: derived facts and pending proposals
		`CREATE TABLE IF NOT EXISTS facts (
			id TEXT PRIMARY KEY,
			claim TEXT NOT NULL,
			scope TEXT NOT NULL,
			source_episode_id TEXT NOT NULL,
			valid_from TEXT NOT NULL,
			superseded_by TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'superseded', 'rejected'))
		)`,
		`CREATE INDEX IF NOT EXISTS facts_scope_status_idx ON facts(scope, status, valid_from DESC)`,
		`CREATE TABLE IF NOT EXISTS proposals (
			id TEXT PRIMARY KEY,
			claim TEXT NOT NULL,
			scope TEXT NOT NULL,
			source_episode_id TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted', 'rejected')),
			created_at TEXT NOT NULL,
			expires_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS proposals_status_idx ON proposals(status, created_at DESC)`,
	},
	{ // v4: dense episode embeddings (little-endian float32 blobs)
		`CREATE TABLE IF NOT EXISTS embeddings (
			episode_id TEXT NOT NULL,
			model TEXT NOT NULL,
			dim INTEGER NOT NULL,
			vec BLOB NOT NULL,
			PRIMARY KEY (episode_id, model)
		)`,
		`CREATE INDEX IF NOT EXISTS embeddings_model_idx ON embeddings(model)`,
	},
	{ // v5: fact keys, revisions, evidence quotes and the revision log
		`ALTER TABLE facts ADD COLUMN key TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE facts ADD COLUMN rev INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE facts ADD COLUMN evidence_quote TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE proposals ADD COLUMN key TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE proposals ADD COLUMN evidence_quote TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE proposals ADD COLUMN expected_revision INTEGER NOT NULL DEFAULT 0`,
		`CREATE TABLE IF NOT EXISTS fact_revisions(
			rev INTEGER PRIMARY KEY AUTOINCREMENT,
			fact_id TEXT NOT NULL,
			claim TEXT NOT NULL,
			scope TEXT NOT NULL,
			source_episode_id TEXT NOT NULL,
			evidence_quote TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			valid_from TEXT NOT NULL,
			changed_at TEXT NOT NULL,
			changed_by TEXT NOT NULL DEFAULT 'user'
		)`,
		`CREATE INDEX IF NOT EXISTS fact_revisions_fact_idx ON fact_revisions(fact_id, rev)`,
	},
	{ // v6: commits and links from episodes to the commits they produced
		`CREATE TABLE IF NOT EXISTS commits(
			hash TEXT NOT NULL,
			repo TEXT NOT NULL,
			ts TEXT NOT NULL,
			subject TEXT NOT NULL,
			PRIMARY KEY(hash, repo)
		)`,
		`CREATE TABLE IF NOT EXISTS episode_commits(
			episode_id TEXT NOT NULL,
			commit_hash TEXT NOT NULL,
			repo TEXT NOT NULL,
			PRIMARY KEY(episode_id, commit_hash, repo)
		)`,
		`CREATE INDEX IF NOT EXISTS episode_commits_episode_idx ON episode_commits(episode_id)`,
	},
	{ // v7: episode scopes
		`ALTER TABLE episodes ADD COLUMN scope TEXT NOT NULL DEFAULT 'work'`,
		`CREATE INDEX IF NOT EXISTS episodes_scope_idx ON episodes(scope)`,
	},
	{ // v8: OAuth clients, grants, authorization codes and tokens
		`CREATE TABLE IF NOT EXISTS oauth_clients(
			client_id TEXT PRIMARY KEY,
			name TEXT NOT NULL DEFAULT '',
			redirect_uris TEXT NOT NULL DEFAULT '[]',
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS oauth_grants(
			id TEXT PRIMARY KEY,
			client_id TEXT NOT NULL,
			scopes TEXT NOT NULL,
			label TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			revoked_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS oauth_grants_client_idx ON oauth_grants(client_id)`,
		`CREATE TABLE IF NOT EXISTS oauth_codes(
			code_hash TEXT PRIMARY KEY,
			client_id TEXT NOT NULL,
			grant_id TEXT NOT NULL,
			scopes TEXT NOT NULL,
			redirect_uri TEXT NOT NULL,
			code_challenge TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			used_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS oauth_refresh_tokens(
			token_hash TEXT PRIMARY KEY,
			grant_id TEXT NOT NULL,
			client_id TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL,
			revoked_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS oauth_access_tokens(
			jti TEXT PRIMARY KEY,
			grant_id TEXT NOT NULL,
			client_id TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL,
			revoked_at TEXT NOT NULL DEFAULT ''
		)`,
	},
	{ // v9: OIDC nonce on authorization codes + negative context boundaries
		`ALTER TABLE oauth_codes ADD COLUMN nonce TEXT NOT NULL DEFAULT ''`,
		`CREATE TABLE IF NOT EXISTS boundaries(
			id TEXT PRIMARY KEY,
			rule TEXT NOT NULL,
			scope TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			revoked_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS boundaries_scope_idx ON boundaries(scope, revoked_at)`,
	},
	{ // v10: hosted accounts, sessions and per-user grants
		`CREATE TABLE IF NOT EXISTS accounts(
			id TEXT PRIMARY KEY,
			email TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL DEFAULT '',
			password_hash TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS sessions(
			token_hash TEXT PRIMARY KEY,
			account_id TEXT NOT NULL,
			created_at TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			revoked_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS sessions_account_idx ON sessions(account_id)`,
		`ALTER TABLE oauth_grants ADD COLUMN user_id TEXT NOT NULL DEFAULT 'usr_local'`,
	},
	{ // v11: tombstones so deletions propagate through sync
		`CREATE TABLE IF NOT EXISTS tombstones(
			id TEXT NOT NULL,
			kind TEXT NOT NULL CHECK (kind IN ('episode', 'fact')),
			deleted_at TEXT NOT NULL,
			PRIMARY KEY (id, kind)
		)`,
		`CREATE INDEX IF NOT EXISTS tombstones_kind_idx ON tombstones(kind, deleted_at)`,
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
	// One choke point: redact before hashing, storing and FTS indexing so the
	// content id, stored text and search index all agree.
	e.Text = redact.Text(e.Text)
	// An empty scope means "unspecified": new episodes get work and existing
	// episodes keep the scope they already have. An explicit scope also
	// re-tags an episode that was captured earlier under another scope.
	e.Scope = strings.TrimSpace(e.Scope)
	scopeExplicit := e.Scope != ""
	if !scopeExplicit {
		e.Scope = "work"
	}
	if e.ID == "" {
		e.ID = episodeID(e)
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO episodes(id, source, role, ts, text, conversation_id, project, scope)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.Source, e.Role, formatTS(e.TS), e.Text, e.ConversationID, e.Project, e.Scope)
	if err != nil {
		return Episode{}, fmt.Errorf("insert episode: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if scopeExplicit {
			if _, err := s.db.ExecContext(ctx,
				`UPDATE episodes SET scope = ? WHERE id = ? AND scope <> ?`,
				e.Scope, e.ID, e.Scope); err != nil {
				return Episode{}, fmt.Errorf("retag episode: %w", err)
			}
		}
		var actual string
		if err := s.db.QueryRowContext(ctx, `SELECT scope FROM episodes WHERE id = ?`, e.ID).Scan(&actual); err == nil {
			e.Scope = actual
		}
	}
	return e, nil
}

// DeriveEpisodeID returns the deterministic content id an episode would get.
func DeriveEpisodeID(e Episode) string { return episodeID(e) }

// AuditHash is the chain hash for row e given the previous row's hash.
func AuditHash(prevHash string, e AuditEntry) (string, error) {
	return auditHash(prevHash, auditRowOf(e))
}

// AuditRow returns the canonical row hashed into the chain.
func AuditRow(e AuditEntry) map[string]any { return auditRowOf(e) }

// GetEpisode returns the episode with the given id.
func (s *Store) GetEpisode(ctx context.Context, id string) (Episode, error) {
	var e Episode
	var ts string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, source, role, ts, text, conversation_id, project, scope FROM episodes WHERE id = ?`, id).
		Scan(&e.ID, &e.Source, &e.Role, &ts, &e.Text, &e.ConversationID, &e.Project, &e.Scope)
	if err != nil {
		return Episode{}, err
	}
	e.TS, err = parseTS(ts)
	if err != nil {
		return Episode{}, fmt.Errorf("episode ts: %w", err)
	}
	return e, nil
}

// ListProjects returns distinct non-empty episode projects with ts >= since.
// A zero since includes all episodes. Projects are sorted for stable output.
func (s *Store) ListProjects(ctx context.Context, since time.Time) ([]string, error) {
	query := `SELECT DISTINCT project FROM episodes WHERE project != ''`
	var args []any
	if !since.IsZero() {
		query += ` AND ts >= ?`
		args = append(args, formatTS(since))
	}
	query += ` ORDER BY project`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var project string
		if err := rows.Scan(&project); err != nil {
			return nil, fmt.Errorf("scan project: %w", err)
		}
		out = append(out, project)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("project rows: %w", err)
	}
	return out, nil
}

// EpisodesByProject returns episodes for project with ts >= since, oldest
// first. A zero since includes all episodes.
func (s *Store) EpisodesByProject(ctx context.Context, project string, since time.Time) ([]Episode, error) {
	query := `SELECT id, source, role, ts, text, conversation_id, project, scope FROM episodes WHERE project = ?`
	args := []any{project}
	if !since.IsZero() {
		query += ` AND ts >= ?`
		args = append(args, formatTS(since))
	}
	query += ` ORDER BY ts ASC, id ASC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("episodes by project: %w", err)
	}
	defer rows.Close()
	out := []Episode{}
	for rows.Next() {
		var e Episode
		var ts string
		if err := rows.Scan(&e.ID, &e.Source, &e.Role, &ts, &e.Text, &e.ConversationID, &e.Project, &e.Scope); err != nil {
			return nil, fmt.Errorf("scan episode: %w", err)
		}
		e.TS, err = parseTS(ts)
		if err != nil {
			return nil, fmt.Errorf("episode ts: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("episode rows: %w", err)
	}
	return out, nil
}

// LinkCommit upserts the commit row and links it to episodeID. Linking the same
// episode/commit/repo again is a no-op.
func (s *Store) LinkCommit(ctx context.Context, episodeID string, c Commit) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin link commit: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO commits(hash, repo, ts, subject) VALUES (?, ?, ?, ?)
		 ON CONFLICT(hash, repo) DO UPDATE SET ts = excluded.ts, subject = excluded.subject`,
		c.Hash, c.Repo, c.TS, c.Subject); err != nil {
		tx.Rollback()
		return fmt.Errorf("upsert commit: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO episode_commits(episode_id, commit_hash, repo) VALUES (?, ?, ?)`,
		episodeID, c.Hash, c.Repo); err != nil {
		tx.Rollback()
		return fmt.Errorf("link commit: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit link: %w", err)
	}
	return nil
}

// CommitsForEpisode returns commits linked to episodeID, newest first. It
// returns an empty slice when there are none.
func (s *Store) CommitsForEpisode(ctx context.Context, episodeID string) ([]Commit, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT c.hash, c.repo, c.ts, c.subject
		 FROM episode_commits ec
		 JOIN commits c ON c.hash = ec.commit_hash AND c.repo = ec.repo
		 WHERE ec.episode_id = ?
		 ORDER BY c.ts DESC, c.hash ASC`, episodeID)
	if err != nil {
		return nil, fmt.Errorf("commits for episode: %w", err)
	}
	defer rows.Close()
	out := []Commit{}
	for rows.Next() {
		var c Commit
		if err := rows.Scan(&c.Hash, &c.Repo, &c.TS, &c.Subject); err != nil {
			return nil, fmt.Errorf("scan commit: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("commit rows: %w", err)
	}
	return out, nil
}

// scopeClause builds an "AND <col> IN (?,...)" filter for the given scopes.
// An empty scope list yields no clause and no filter.
func scopeClause(col string, scopes []string) (string, []any) {
	seen := map[string]bool{}
	clean := make([]string, 0, len(scopes))
	for _, sc := range scopes {
		sc = strings.TrimSpace(sc)
		if sc == "" || seen[sc] {
			continue
		}
		seen[sc] = true
		clean = append(clean, sc)
	}
	if len(clean) == 0 {
		return "", nil
	}
	var sb strings.Builder
	sb.WriteString(` AND `)
	sb.WriteString(col)
	sb.WriteString(` IN (`)
	for i := range clean {
		if i > 0 {
			sb.WriteString(`,`)
		}
		sb.WriteString(`?`)
	}
	sb.WriteString(`)`)
	args := make([]any, 0, len(clean))
	for _, sc := range clean {
		args = append(args, sc)
	}
	return sb.String(), args
}

// Search runs a full-text search. limit is clamped to 1..20. since and until
// bound ts inclusively when non-zero. scopes filters episodes by scope; nil or
// empty means no filter. A query with no tokens returns no hits and no error.
// The boolean reports whether limit cut the result set.
func (s *Store) Search(ctx context.Context, query string, limit int, since, until time.Time, scopes []string) ([]Hit, bool, error) {
	if limit <= 0 {
		limit = 5
	}
	if limit > 20 {
		limit = 20
	}
	return s.searchN(ctx, query, limit, since, until, scopes)
}

// searchN runs the FTS query with an explicit limit (no 1..20 clamp) for
// internal legs such as hybrid retrieval.
func (s *Store) searchN(ctx context.Context, query string, limit int, since, until time.Time, scopes []string) ([]Hit, bool, error) {
	match := BuildFTSQuery(query)
	if match == "" {
		return []Hit{}, false, nil
	}
	var sb strings.Builder
	sb.WriteString(`SELECT e.id, e.text, e.source, e.role, e.ts, e.scope, bm25(episodes_fts) AS rank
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
	if clause, sargs := scopeClause("e.scope", scopes); clause != "" {
		sb.WriteString(clause)
		args = append(args, sargs...)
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
		if err := rows.Scan(&h.EpisodeID, &h.Text, &h.Source, &h.Role, &h.TS, &h.Scope, &raw); err != nil {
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

// auditRowOf builds the canonical row hashed into the chain; hash is excluded.
// Keys are sorted by encoding/json when marshaling a map, giving canonical JSON.
func auditRowOf(e AuditEntry) map[string]any {
	ids := e.ResultIDs
	if ids == nil {
		ids = []string{}
	}
	return map[string]any{
		"seq":          e.Seq,
		"ts":           e.TS,
		"actor":        e.Actor,
		"action":       e.Action,
		"scope":        e.Scope,
		"query_hash":   e.QueryHash,
		"result_ids":   ids,
		"result_count": e.ResultCount,
		"prev_hash":    e.PrevHash,
	}
}

// auditHash is SHA-256 over prevHash followed by the canonical JSON of the
// row without its hash field.
func auditHash(prevHash string, row map[string]any) (string, error) {
	canon, err := json.Marshal(row)
	if err != nil {
		return "", fmt.Errorf("encode audit row: %w", err)
	}
	sum := sha256.Sum256(append([]byte(prevHash), canon...))
	return hex.EncodeToString(sum[:]), nil
}

// AppendAudit appends one row to the audit hash chain, assigning seq and hash.
func (s *Store) AppendAudit(ctx context.Context, e AuditEntry) error {
	if e.TS == "" {
		e.TS = time.Now().UTC().Format(time.RFC3339)
	}
	if e.ResultIDs == nil {
		e.ResultIDs = []string{}
	}
	if e.ResultCount == 0 {
		e.ResultCount = len(e.ResultIDs)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin audit: %w", err)
	}
	var prevSeq int64
	var prevHash string
	err = tx.QueryRowContext(ctx, `SELECT seq, hash FROM audit ORDER BY seq DESC LIMIT 1`).Scan(&prevSeq, &prevHash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		tx.Rollback()
		return fmt.Errorf("read audit head: %w", err)
	}
	if errors.Is(err, sql.ErrNoRows) {
		prevSeq, prevHash = 0, ""
	}
	e.Seq = prevSeq + 1
	e.PrevHash = prevHash
	row := auditRowOf(e)
	hash, err := auditHash(prevHash, row)
	if err != nil {
		tx.Rollback()
		return err
	}
	e.Hash = hash
	idsJSON, err := json.Marshal(e.ResultIDs)
	if err != nil {
		tx.Rollback()
		return fmt.Errorf("encode result ids: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO audit(seq, ts, actor, action, scope, query_hash, result_ids, result_count, prev_hash, hash)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.Seq, e.TS, e.Actor, e.Action, e.Scope, e.QueryHash, string(idsJSON), e.ResultCount, e.PrevHash, e.Hash); err != nil {
		tx.Rollback()
		return fmt.Errorf("insert audit: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit audit: %w", err)
	}
	return nil
}

// ListAudit returns audit rows newest first (seq descending). A limit <= 0
// returns every row.
func (s *Store) ListAudit(ctx context.Context, limit int) ([]AuditEntry, error) {
	query := `SELECT seq, ts, actor, action, scope, query_hash, result_ids, result_count, prev_hash, hash
		FROM audit ORDER BY seq DESC`
	var args []any
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list audit: %w", err)
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var idsJSON string
		if err := rows.Scan(&e.Seq, &e.TS, &e.Actor, &e.Action, &e.Scope, &e.QueryHash,
			&idsJSON, &e.ResultCount, &e.PrevHash, &e.Hash); err != nil {
			return nil, fmt.Errorf("scan audit: %w", err)
		}
		if idsJSON != "" {
			if err := json.Unmarshal([]byte(idsJSON), &e.ResultIDs); err != nil {
				return nil, fmt.Errorf("decode audit result ids: %w", err)
			}
		}
		if e.ResultIDs == nil {
			e.ResultIDs = []string{}
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("audit rows: %w", err)
	}
	return out, nil
}
