# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `sephira completion <bash|zsh|fish>` prints a completion script for the subcommands and the flags of `capture`, `search` and `audit`.

## [0.18.1] - 2026-12-22

### Added

- Official MCP Registry manifest (`server.json`) listing the hosted Streamable HTTP endpoint, with a 512×512 icon.
- A browser `GET /mcp` now explains that the URL is the MCP endpoint (405, spec-compliant) and `/mcp/` redirects to `/mcp` instead of returning a bare 404.

## [0.18.0] - 2026-12-21

### Added

- Postgres + row-level security backend for hosted mode (issue #84): `internal/store`
  gains `Data` and `Control` interfaces (MCP, HTTP API and OAuth server now take those,
  not `*store.Store`); `internal/pgstore` implements them with mirrored tables, a
  generated `tsvector` ('simple') full-text column (GIN), `bytea` vectors ranked in Go,
  a per-account advisory-locked audit hash chain, and `FORCE ROW LEVEL SECURITY` on
  every data table keyed on `current_setting('sephira.account_id')`. Per-account pools
  pin that setting on connect so isolation is enforced by the database. `sephira serve
  -hosted -store postgres` (env `SEPHIRA_PG_DSN`, optional `SEPHIRA_PG_ADMIN_DSN` to
  run `pgstore.Migrate` at startup) selects it; SQLite remains the default. CI adds a
  Postgres service job running the pgstore conformance tests (control plane, RLS
  isolation, data/search/audit/tombstones); verified locally with the full OIDC hosted
  flow (19/19 smoke checks) against Postgres 19.

## [0.17.0] - 2026-12-21

### Added

- Bundled local embedding model (issue #82): `internal/embed/local` embeds text
  offline with a quantised Model2Vec model (`potion-base-8M`, 29,528 × 256 int8,
  MIT) compiled into the binary (~7.7 MB), reproducing the model's BERT WordPiece
  preprocessing in Go. `embed.FromEnv()` now returns it by default; embeddings are
  only disabled with `SEPHIRA_EMBED=off`, and `SEPHIRA_EMBED_URL` +
  `SEPHIRA_EMBED_MODEL` still select an OpenAI-compatible endpoint instead.
  `sephira index` works with no configuration; hybrid search (FTS5 + vectors via
  RRF) is on by default. Vectors are stored under the model name
  `local/potion-base-8M`.

### Added

- `docs/clients.md`: copy-paste MCP configuration for Claude Code, Claude Desktop, Cursor,
  Zed, Codex CLI, Gemini CLI, Windsurf, Cline, Roo Code, OpenCode and Hermes, plus the
  hosted HTTP endpoint and troubleshooting notes; flags that only Claude Desktop was
  exercised by the maintainer.
- `docs/architecture.md`: component map with a diagram, package tour, a scoped read end
  to end, the audit hash chain, negative context and the data/isolation model; linked
  from the README Docs list and AGENTS.md "Read first".

## [0.16.0] - 2026-12-21

### Added

- `sephira export -out bundle.json [-db path]` and `sephira import -in bundle.json [-db path]`:
  offline backup/restore as `{"version":1,"episodes":[...],"facts":[...],"boundaries":[...]}`
  (episodes, active facts, non-revoked boundaries; bundle written 0600, parent dirs created).
  Import validates the version and is idempotent by id via `ImportEpisode`/`ImportFact`/
  `ImportBoundary`; existing rows are counted and left untouched.
- Go fuzz targets `FuzzRead` for the file-parsing capture adapters (antigravity, claudecode,
  cline, codex, gemini, roo), seeded from the synthetic fixtures: arbitrary bytes never panic
  and every returned episode has a role and text. Clean under `-fuzztime=4s` each.

## [0.15.0] - 2026-12-21

### Added

- `sephira audit -verify`: walks the audit hash chain in seq order, recomputes every
  row's hash with the append-time canonical encoding and reports `audit chain ok, N rows`
  or the first broken seq (exit 1). New `store.VerifyAudit`.
- `sephira search -scope s` (one of the five scopes, comma separated allowed) plus
  `-since` / `-until` (RFC3339) passed to the store search; unknown scope lists the five
  valid names; inverted range is an error.
- `sephira doctor -json`: the same rows as JSON (`name`, `path`, `exists`, `files`,
  `error?`).
- `sephira capture -dry-run`: counts episodes per source against a throwaway database and
  checkpoint directory — the real store and its checkpoints are never touched.

## [0.14.0] - 2026-12-21

### Added

- `sephira forget <episode-id|fact-id> [-db path]`: removes an episode (its FTS entry via
  the delete trigger, embeddings, commit links, pending proposals and the facts that cite
  it as their source episode) or one fact with its revisions. Records content-free
  tombstones (migration v11) and one audit row `action: "forget"` with the scope and a
  count only.
- Sync deletions: `sephira sync` sends tombstones as `deleted: [{id, kind, deleted_at}]`
  to `POST /v1/import`; the hosted store removes the matching rows (the episode cascade
  applies) and the response adds `deleted: {received, deleted}`. Idempotent: a tombstone
  for a row that is already gone counts as received, not deleted.
- Protocol §7.1 and §8 document tombstones and `forget`; §10 no longer claims hosted mode
  is not part of this version.

## [0.13.0] - 2026-12-21

### Added

- Hosted audit page: `GET /audit` (session-gated, linked from the home page) shows the
  signed-in account's last 200 audit rows — seq, time, actor, action, scope, hit count and
  hash prefix — from its own store, newest first.
- `scripts/oidc-smoke.py`: end-to-end OIDC smoke test for a hosted provider; passes 19/19
  against `https://sephira.ngugi.work` (discovery, JWKS, DCR, signup/session, PKCE
  consent, token + `id_token` verified against the JWKS, userinfo, `/bundle`, `/mcp`,
  refresh rotation, reuse rejection).

### Changed

- Hosted provider redeployed: `https://sephira.ngugi.work` runs the current release.

### Added

- Hosted audit page: `GET /audit` (session-gated, linked from the home page) shows the
  signed-in account's last 200 audit rows — seq, time, actor, action, scope, hit count and
  hash prefix — read from its own store, newest first; `/audit` without a session redirects
  to `/login?next=/audit`; the page is `no-store` with the same CSP as the other account pages.
- `scripts/oidc-smoke.py`: end-to-end OIDC smoke test for a hosted provider (discovery,
  JWKS, dynamic client registration, signup/session, PKCE consent, token exchange with the
  `id_token` verified against the JWKS, userinfo, `/bundle`, MCP `tools/call`, refresh
  rotation and reuse rejection); exits non-zero on any failure.

## [0.12.1] - 2026-12-21

### Fixed

- `sephira capture` kept checkpoints in one global directory (`~/.local/share/sephira/`)
  shared by every database, so capturing the same sources into a second database reported
  `0 new episodes`. Default checkpoints now live in `<db path>.checkpoints/`, one set per
  database (`-checkpoint-dir` still overrides). Existing databases re-import once; episode
  ids are deterministic so nothing duplicates.

## [0.12.0] - 2026-12-21

### Added

- Antigravity capture adapter (`internal/capture/antigravity`, source `antigravity`; verified on
  real files: macOS, Antigravity IDE 2.8.0, 28 transcripts → 1,063 episodes):
  reads Google Antigravity's data under `~/.gemini/antigravity`, `antigravity-ide` and
  `antigravity-cli` (override with `SEPHIRA_ANTIGRAVITY_DIR`): workspace from
  `conversation_summaries.db`, turns from
  `brain/<conversation id>/.system_generated/logs/transcript_full.jsonl`
  (USER_INPUT → user, PLANNER_RESPONSE with text → assistant; system, tool and error
  steps skipped, `<USER_REQUEST>` wrapper stripped). Added to `sephira doctor` and
  `sephira capture -source all`; checkpoint file `antigravity.checkpoint.json`.

## [0.11.0] - 2026-12-21

### Added (hosted mode)

- `sync` scope (shown on the consent screen as "Import your data") and `POST /v1/import`:
  idempotent-by-id import of episodes, active facts and boundaries into the caller's store
  (max 5000 items per array, 32 MiB body); returns per-type `received / imported / existing`
  counts; one audit row `action: "sync"` with the number of new rows per request; 403
  `scope_denied` without the scope.
- `sephira sync -server URL [-token-file path] [-db path] [-batch n]`: exports the local
  database (all episodes, active facts, boundaries) and posts it in batches; reads the
  access token from `$SEPHIRA_TOKEN` or `-token-file` (never from the command line).
- Store import helpers: `AllEpisodes`, `ImportEpisode`, `ImportFact`, `ImportBoundary`
  (preserve ids, skip existing rows, reject non-active facts).

- `sephira serve -hosted [-data-dir dir]`: sign-up (`/signup`), login (`/login`), logout
  (`/logout`) and a home page showing the signed-in account and the issuer URL. Accounts,
  sessions and OAuth tables live in the control database; each account's memory is
  `<data-dir>/users/<id>/sephira.db`, resolved from the bearer token's `sub` for `/mcp`
  and `/bundle`. Account ids are validated (`usr_` + 12 hex) so a token subject cannot
  escape the data directory.
- Sessions: opaque 32-byte tokens in an HttpOnly, SameSite=Lax (Secure over https) cookie,
  stored as SHA-256 hashes with a 30-day expiry; logout and expiry revoke them. Login
  attempts are limited to 10 per 15 minutes per client.
- `/oauth/authorize` in hosted mode requires a signed-in session (`/login?next=…`
  redirect otherwise); grants are owned by the account and access/ID tokens carry the
  account id as `sub`; the `profile` `name` claim and `/userinfo` name come from the
  account.
- `store.Grant.UserID` and `oauth.Server.CurrentUser`, `LoginPath` and `NameFor` hooks.

### Changed

- OAuth grants carry `user_id` (default `usr_local`) for the hosted multi-account path.

### Added (hosted accounts, groundwork)

- Migration v10: `accounts(id, email UNIQUE, name, password_hash, created_at)` and
  `sessions(token_hash, account_id, created_at, expires_at, revoked_at)`.
- `internal/auth`: argon2id password hashing (19 MiB, t=2, p=1, PHC string format) using
  `golang.org/x/crypto/argon2` — the dependency exists because the standard library has
  no password KDF and hand-rolled hashing is not acceptable for account passwords.
- `sephira account add <email> [-name "Display Name"]` (password read from stdin) and
  `sephira account list` for bootstrapping accounts.

## [0.10.0] - 2026-12-21

### Added

- OAuth 2.1 authorization server (`sephira serve`): dynamic client registration (RFC 7591),
  authorization code with PKCE S256 and a plain-language consent screen where scopes can be
  deselected, EdDSA (Ed25519) access tokens valid for 15 minutes, opaque 30-day refresh tokens
  rotated on use, revocation endpoint, and `/.well-known/oauth-protected-resource` /
  `/.well-known/oauth-authorization-server` metadata.
- Store migration v8: `oauth_clients`, `oauth_grants`, `oauth_codes`, `oauth_refresh_tokens`,
  `oauth_access_tokens` (codes and refresh tokens stored as SHA-256 hashes only).
- Streamable HTTP transport: `sephira serve` exposes stateless `POST /mcp` (JSON-RPC with the
  same four tools), with per-request scopes taken from the bearer token's grant and the audit
  actor set to `http:<client_id>`; missing, expired or revoked tokens get `401` with a
  `WWW-Authenticate` challenge pointing at the protected-resource metadata; `GET /healthz`.
- `sephira grants list` and `sephira grants revoke <id>`.
- `GET /bundle?scope=<scope>&max_tokens=<n>`: compact context card (active facts and recent
  episodes of one granted scope), trimmed to the token budget, `Cache-Control: private, max-age=60`.
- OpenID Connect layer on the same server: `GET /.well-known/openid-configuration`,
  `GET /jwks.json` (one Ed25519 key, `kid` = RFC 7638 thumbprint in every JWT header),
  `openid` and `profile` scopes, `id_token` (`iss sub aud iat exp nonce name?`) returned
  by `POST /oauth/token` when `openid` is granted, and `GET|POST /userinfo` (403
  `insufficient_scope` without `openid`). `sephira serve -name "<display name>"` sets the
  profile name.
- Negative context: `boundaries` table (migration v9, together with `oauth_codes.nonce`),
  `sephira boundary add "<rule>" [-scope s]`, `list`, `remove <id>`; rules are never
  FTS-indexed and never returned as facts or search hits; `get_context` and `/bundle`
  always return the active rules for the scope in `boundaries`, outside the token budget.
- ADR-6 (OpenID Connect on the OAuth server) and ADR-7 (boundaries, not facts) in
  `docs/design.md`; protocol §3, §4.2, §4.6, §5.1 and §7 updated.

### Changed

- The MCP server can be built for one authenticated principal (`mcp.NewScopedServer`) instead of
  reading `SEPHIRA_SCOPES`; stdio behaviour is unchanged.

## [0.8.0] - 2026-12-20

### Added

- One-time redaction scrub on first open of an upgraded database: pre-redaction episodes,
  fact claims, fact revisions, proposal claims and evidence quotes are rewritten in place
  (episode ids kept); embeddings of changed episodes are dropped so `sephira index` refreshes
  them.
- Explicit `sephira capture -scope` (or `SEPHIRA_SCOPE`) re-tags an episode already captured
  under another scope; an unspecified scope keeps the existing one.
- Refused MCP calls are audited: `search_denied`, `read_denied`, `propose_denied` (no result
  ids, requested scope and query hash kept).
- `remember` now requires the claim's scope and the source episode's scope to be granted
  read scopes, and rejects requests targeting or citing outside them with `scope_denied`.

### Changed

- Bare all-letter values are redacted for unambiguous secret keys (`password`, `api_key`,
  `secret`, `client_secret`, `access_token`, `refresh_token`, `auth_token`); generic `token`
  still needs a digit or punctuation to avoid redacting identifiers.
- `get_episode` scope denial audit action is now `read_denied` (was `read` with no results).

## [0.7.0] - 2026-12-20

### Added

- Scope enforcement: `episodes.scope` (migration v7, default `work`), `sephira capture -scope`
  with `SEPHIRA_SCOPE` fallback, scope filters on BM25, vector and hybrid search, and MCP
  granted scopes from `SEPHIRA_SCOPES` (unset grants all five read scopes + `propose`).
  `search_memory`, `get_context`, `remember` and `get_episode` return `scope_denied` for
  anything outside the granted set, and `search_memory` audits the effective scopes.
- Secret redaction: `internal/redact` (PEM private keys, AWS ids, GitHub/OpenAI/Anthropic/
  Slack/Google tokens, JWTs, Bearer tokens, URL credentials, secret key/value pairs) applied
  in `Store.AddEpisode` before hashing, storage and FTS indexing. Always on.

### Changed

- `Episode` and `Hit` carry `scope`; store search methods take a scope filter (nil = all).

## [0.6.0] - 2026-12-20

### Added

- Hybrid retrieval: `internal/embed` (OpenAI-compatible `/embeddings` client), an
  `embeddings` table, cosine vector search, RRF (k=60) fusion with FTS5 BM25, and
  keyword fallback when no embedder is configured or the call fails. `search_memory`
  reports `retrieval: hybrid|keyword`.
- `sephira index` CLI to embed episodes in batches (idempotent).
- Fact integrity: `key` + `revision` on facts, immutable `fact_revisions` log, and
  conflict-safe replacement through `expected_revision` (error code `conflict`,
  `*store.ErrRevisionConflict`). `remember` gains optional `key`, `evidence_quote`
  (validated against the source episode) and `expected_revision`.
- `get_context` returns `revision`, `key` and `validity` per fact and hides
  stale/unverifiable facts, counted in `stale_hidden`.
- Commit links: `commits` + `episode_commits` tables, `internal/gitlink` (commits
  within [episode - 2m, episode + 20m] in the episode's repo), `sephira link` CLI,
  run best-effort after capture; `get_episode` returns `commits`.

## [0.5.1] - 2026-12-20

### Fixed

- Gemini adapter dropped assistant messages whose `type` was a model name (e.g.
  `qwen`) used by Gemini CLI forks. Any non-empty type other than
  info/error/warning/system/tool is now treated as an assistant turn. Verified on a
  real fork chat file: 49 messages, 48 assistant turns captured (was 1/49).

## [0.5.0] - 2026-12-20

### Added

- `sephira doctor` command: per-source path, existence and session file count.
- `opencode.Detect` helper used by doctor.

### Changed

- `sephira capture -source all` no longer aborts on the first failing source: it prints
  `source: error: ...` for that source, captures the rest, and exits non-zero at the end.

## [0.4.0] - 2026-12-20

### Changed

- Renamed the project to Sephira: repository `Allan-Ngugi-Nganga/sephira`, Go module
  `github.com/Allan-Ngugi-Nganga/sephira`, CLI binary `sephira`, environment variables
  with the `SEPHIRA_` prefix, default database `~/.local/share/sephira/sephira.db`, MCP
  server name `sephira`. No functional changes.

## [0.3.0] - 2026-12-20

### Added

- `sephira search` CLI subcommand with `-limit`, `-json` and an audit row per search.
- README notes for prebuilt Releases binaries and the macOS quarantine step.

## [0.2.0] - 2026-12-16

### Added

- SQLite store with FTS5 search and migrations.
- MCP tool `search_memory`.
- MCP tool `get_context`.
- MCP tool `remember` for fact proposals.
- MCP tool `get_episode`.
- Audit table with a SHA-256 hash chain over every read and proposal.
- `sephira capture` CLI.
- Capture adapters: Hermes, Claude Code, Codex, Gemini CLI, Cline, Roo Code,
  Cursor, Windsurf, OpenCode.
- `sephira review` CLI to accept or reject pending proposals.

## [0.1.0] - 2026-11-11

### Added

- Design documents: problem, design, protocol, capture matrix and roadmap.
- Protocol contract for tools, scopes, errors and token model.

[0.2.0]: https://github.com/Allan-Ngugi-Nganga/sephira/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/Allan-Ngugi-Nganga/sephira/releases/tag/v0.1.0
