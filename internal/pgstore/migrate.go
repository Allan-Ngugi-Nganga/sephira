package pgstore

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// dataTables are the per-account tables protected by row-level security.
var dataTables = []string{
	"episodes", "facts", "fact_revisions", "proposals", "boundaries",
	"embeddings", "commits", "episode_commits", "tombstones", "audit",
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS accounts (
	id text PRIMARY KEY,
	email text NOT NULL UNIQUE,
	name text NOT NULL DEFAULT '',
	password_hash text NOT NULL,
	created_at text NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
	token_hash text PRIMARY KEY,
	account_id text NOT NULL,
	created_at text NOT NULL,
	expires_at text NOT NULL,
	revoked_at text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS sessions_account_idx ON sessions(account_id);
CREATE TABLE IF NOT EXISTS oauth_clients (
	client_id text PRIMARY KEY,
	name text NOT NULL DEFAULT '',
	redirect_uris text NOT NULL DEFAULT '[]',
	created_at text NOT NULL
);
CREATE TABLE IF NOT EXISTS oauth_grants (
	id text PRIMARY KEY,
	client_id text NOT NULL,
	user_id text NOT NULL DEFAULT 'usr_local',
	scopes text NOT NULL,
	label text NOT NULL DEFAULT '',
	created_at text NOT NULL,
	revoked_at text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS oauth_grants_client_idx ON oauth_grants(client_id);
CREATE TABLE IF NOT EXISTS oauth_codes (
	code_hash text PRIMARY KEY,
	client_id text NOT NULL,
	grant_id text NOT NULL,
	scopes text NOT NULL,
	redirect_uri text NOT NULL,
	code_challenge text NOT NULL,
	nonce text NOT NULL DEFAULT '',
	expires_at text NOT NULL,
	used_at text NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS oauth_refresh_tokens (
	token_hash text PRIMARY KEY,
	grant_id text NOT NULL,
	client_id text NOT NULL,
	expires_at text NOT NULL,
	created_at text NOT NULL,
	revoked_at text NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS oauth_access_tokens (
	jti text PRIMARY KEY,
	grant_id text NOT NULL,
	client_id text NOT NULL,
	expires_at text NOT NULL,
	created_at text NOT NULL,
	revoked_at text NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS episodes (
	account_id text NOT NULL,
	id text NOT NULL,
	source text NOT NULL,
	role text NOT NULL,
	ts text NOT NULL,
	text text NOT NULL,
	conversation_id text NOT NULL DEFAULT '',
	project text NOT NULL DEFAULT '',
	scope text NOT NULL DEFAULT 'work',
	tsv tsvector GENERATED ALWAYS AS (to_tsvector('simple', text)) STORED,
	PRIMARY KEY (account_id, id)
);
CREATE INDEX IF NOT EXISTS episodes_scope_idx ON episodes(account_id, scope, ts);
CREATE INDEX IF NOT EXISTS episodes_tsv_idx ON episodes USING GIN (tsv);

CREATE TABLE IF NOT EXISTS facts (
	account_id text NOT NULL,
	id text NOT NULL,
	claim text NOT NULL,
	scope text NOT NULL,
	source_episode_id text NOT NULL,
	valid_from text NOT NULL,
	superseded_by text NOT NULL DEFAULT '',
	status text NOT NULL DEFAULT 'active',
	key text NOT NULL DEFAULT '',
	rev integer NOT NULL DEFAULT 1,
	evidence_quote text NOT NULL DEFAULT '',
	rid bigserial NOT NULL,
	PRIMARY KEY (account_id, id)
);
CREATE INDEX IF NOT EXISTS facts_scope_status_idx ON facts(account_id, scope, status, valid_from DESC);

CREATE TABLE IF NOT EXISTS fact_revisions (
	account_id text NOT NULL,
	rev bigserial NOT NULL,
	fact_id text NOT NULL,
	claim text NOT NULL,
	scope text NOT NULL,
	source_episode_id text NOT NULL,
	evidence_quote text NOT NULL DEFAULT '',
	status text NOT NULL,
	valid_from text NOT NULL,
	changed_at text NOT NULL,
	changed_by text NOT NULL DEFAULT 'user'
);
CREATE INDEX IF NOT EXISTS fact_revisions_fact_idx ON fact_revisions(account_id, fact_id, rev);

CREATE TABLE IF NOT EXISTS proposals (
	account_id text NOT NULL,
	id text NOT NULL,
	claim text NOT NULL,
	scope text NOT NULL,
	source_episode_id text NOT NULL,
	status text NOT NULL DEFAULT 'pending',
	created_at text NOT NULL,
	expires_at text NOT NULL,
	key text NOT NULL DEFAULT '',
	evidence_quote text NOT NULL DEFAULT '',
	expected_revision integer NOT NULL DEFAULT 0,
	PRIMARY KEY (account_id, id)
);

CREATE TABLE IF NOT EXISTS boundaries (
	account_id text NOT NULL,
	id text NOT NULL,
	rule text NOT NULL,
	scope text NOT NULL DEFAULT '',
	created_at text NOT NULL,
	revoked_at text NOT NULL DEFAULT '',
	PRIMARY KEY (account_id, id)
);

CREATE TABLE IF NOT EXISTS embeddings (
	account_id text NOT NULL,
	episode_id text NOT NULL,
	model text NOT NULL,
	dim integer NOT NULL,
	vec bytea NOT NULL,
	PRIMARY KEY (account_id, episode_id, model)
);

CREATE TABLE IF NOT EXISTS commits (
	account_id text NOT NULL,
	hash text NOT NULL,
	repo text NOT NULL,
	ts text NOT NULL,
	subject text NOT NULL,
	PRIMARY KEY (account_id, hash, repo)
);

CREATE TABLE IF NOT EXISTS episode_commits (
	account_id text NOT NULL,
	episode_id text NOT NULL,
	commit_hash text NOT NULL,
	repo text NOT NULL,
	PRIMARY KEY (account_id, episode_id, commit_hash, repo)
);

CREATE TABLE IF NOT EXISTS tombstones (
	account_id text NOT NULL,
	id text NOT NULL,
	kind text NOT NULL CHECK (kind IN ('episode', 'fact')),
	deleted_at text NOT NULL,
	PRIMARY KEY (account_id, id, kind)
);

CREATE TABLE IF NOT EXISTS audit (
	account_id text NOT NULL,
	seq bigint NOT NULL,
	ts text NOT NULL,
	actor text NOT NULL,
	action text NOT NULL,
	scope text NOT NULL DEFAULT '',
	query_hash text NOT NULL DEFAULT '',
	result_ids text NOT NULL DEFAULT '[]',
	result_count integer NOT NULL DEFAULT 0,
	prev_hash text NOT NULL DEFAULT '',
	hash text NOT NULL,
	PRIMARY KEY (account_id, seq)
);
`

// Migrate creates the schema and the row-level-security policies (idempotent).
// It must run over a connection that owns the tables (e.g. the database owner);
// the application connects with a non-superuser role so RLS applies.
func Migrate(ctx context.Context, adminDSN string) error {
	conn, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		return fmt.Errorf("connect for migrate: %w", err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, schemaSQL); err != nil {
		return fmt.Errorf("schema: %w", err)
	}
	for _, t := range dataTables {
		stmts := []string{
			fmt.Sprintf(`ALTER TABLE %s ENABLE ROW LEVEL SECURITY`, t),
			fmt.Sprintf(`ALTER TABLE %s FORCE ROW LEVEL SECURITY`, t),
			fmt.Sprintf(`DROP POLICY IF EXISTS tenant_isolation ON %s`, t),
			fmt.Sprintf(`CREATE POLICY tenant_isolation ON %s
				USING (account_id = current_setting('sephira.account_id', true))
				WITH CHECK (account_id = current_setting('sephira.account_id', true))`, t),
		}
		for _, q := range stmts {
			if _, err := conn.Exec(ctx, q); err != nil {
				return fmt.Errorf("rls %s: %w", t, err)
			}
		}
	}
	// If the application role already exists, give it DML access. Creating the
	// role (with its password) is left to the deployment.
	_, _ = conn.Exec(ctx, `
DO $$
BEGIN
	IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'sephira_app') THEN
		GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO sephira_app;
		GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO sephira_app;
	END IF;
END $$`)
	return nil
}
