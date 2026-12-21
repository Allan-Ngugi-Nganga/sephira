# Architecture

Sephira is one Go binary around one SQLite schema. Everything else is a surface on top of
the store: capture adapters write episodes, the MCP layer reads them with scopes, the
HTTP layer adds OAuth/OIDC and accounts, and every read leaves an audit row.

## Map

```mermaid
flowchart LR
  subgraph Local machine
    A1[Claude Code / Codex / Cursor / Gemini / Cline / Roo / Windsurf / OpenCode / Hermes / Antigravity history] --> C[internal/capture/*]
    C -->|episodes, facts, boundaries| S[(SQLite store<br/>internal/store)]
    CL[CLI: capture, search, audit, forget,<br/>export, import, sync, doctor] --> S
    M[internal/mcp<br/>search_memory / get_context /<br/>remember / get_episode] -->|scoped reads<br/>audit rows| S
  end

  subgraph Clients
    D[Claude Desktop: stdio]
    O[other MCP clients: stdio]
    H[HTTP MCP clients / OpenID clients]
    B[/bundle consumers/]
  end

  D -->|spawns sephira mcp| M
  O --> M
  H -->|Bearer token, POST /mcp| HAPI[internal/httpapi]
  B -->|GET /bundle| HAPI
  HAPI --> OA[internal/oauth<br/>JWT, DCR, PKCE, consent, tokens, OIDC]
  OA --> S
  HAPI --> M
  HAPI -->|sync scope: /v1/import| S
```

## Packages

- `cmd/sephira` — the CLI: `mcp`, `serve`, `capture`, `search`, `audit`, `forget`,
  `export`, `import`, `sync`, `grants`, `boundary`, `account`, `review`, `index`, `link`,
  `doctor`.
- `internal/store` — the SQLite schema and every query: migrations v1–v11, episodes +
  FTS5, facts and revisions, proposals, boundaries, commits, embeddings, tombstones,
  OAuth tables, accounts/sessions, and the audit hash chain.
- `internal/capture/*` — one adapter per source (antigravity, claudecode, cline, codex,
  cursor, gemini, hermes, opencode, roo, windsurf; `vscodetasks` shared by cline/roo).
  Each has `Detect`, `Discover`, `Read` and a size-based checkpoint.
- `internal/mcp` — the four MCP tools and their scope checks; `NewScopedServer` builds a
  server for one authenticated principal (HTTP) instead of reading `SEPHIRA_SCOPES`.
- `internal/httpapi` — `POST /mcp` (stateless Streamable HTTP), `GET /bundle`,
  `POST /v1/import`, `/healthz`, and in hosted mode `/signup`, `/login`, `/logout`,
  `/audit` and the consent session gate.
- `internal/oauth` — OAuth 2.1 authorization server + OpenID Connect layer: EdDSA
  access tokens, rotating refresh tokens, DCR, PKCE, consent, revocation, discovery,
  JWKS, `id_token`, `/userinfo`.
- `internal/auth` — argon2id password hashing for hosted accounts.
- `internal/redact` — secret redaction applied at the single `AddEpisode` choke point
  before hashing, storing and FTS indexing.
- `internal/embed` — embeddings for hybrid search: `internal/embed/local` is the bundled
  offline model (potion-base-8M, int8, default), `internal/embed` also has the optional
  OpenAI-compatible HTTP client selected by `SEPHIRA_EMBED_URL`/`SEPHIRA_EMBED_MODEL`.
- `internal/gitlink` — links git commits to episodes by project directory and time window.

## A scoped read, end to end

1. The client sends a tool call. Over stdio, the granted scopes come from
   `SEPHIRA_SCOPES` (default: all five read scopes + `propose`). Over HTTP, the request
   carries `Authorization: Bearer <access JWT>`; `requireAuth` verifies the EdDSA
   signature (key created at `<db dir>/oauth-signing.key`, 0600), checks the token is not
   expired or revoked, and resolves the principal `{ClientID, Grant, Scopes, InternalScopes,
   Sub}`.
2. In hosted mode the subject `sub` selects the account's store through a
   `StoreResolver` (`<data-dir>/users/<usr_…>/sephira.db`).
3. The tool handler checks the requested scopes against the principal's internal scopes.
   A call outside the grant returns `scope_denied` and still writes an audit row
   (`action: search_denied | read_denied | propose_denied`) with the requested scope and
   no result ids.
4. `internal/store` runs the query filtered by scope (FTS5 BM25, optionally fused with
   vector search through RRF), and for `get_context` prepends the active `boundaries`
   outside the token budget.
5. The handler appends one row to `audit`: seq, ts, actor (`http:<client>` or `cli`),
   action, scope, query hash, result ids, result count, `prev_hash` and `hash`.

## Audit chain

`audit` is append-only. Each row's `hash` is SHA-256 over the previous row's hash
followed by the canonical JSON (sorted keys, `encoding/json` of a map) of the row without
its hash field. `sephira audit -verify` (`store.VerifyAudit`) walks rows in seq order,
checks `prev_hash` and recomputes every hash; the first mismatch names the broken seq.
Rows never contain content or secrets — only hashes, ids, counts and scope names.
Deletion (`sephira forget`) is recorded as `action: "forget"` with scope and count only.

## Negative context

`boundaries` is a separate table (rule, scope, created/revoked). Rules are never inserted
into FTS and never returned as search hits or facts; `get_context` and `/bundle` always
return them so an agent can see what it must not say. See ADR-7.

## Data and isolation

One SQLite file per context (local mode: `~/.local/share/sephira/sephira.db`; hosted
mode: one control DB + one file per account under `<data-dir>/users/<id>/`). WAL,
`busy_timeout`, one connection. Checkpoints are per database (`<db>.checkpoints/`).

Postgres (opt-in, hosted mode only): `internal/pgstore` implements the same `store.Data`
and `store.Control` interfaces (`internal/store/iface.go`). Control tables (accounts,
sessions, OAuth) are unscoped; every data table carries `account_id` and has
`ENABLE`/`FORCE ROW LEVEL SECURITY` with a policy on
`current_setting('sephira.account_id')`. `pgstore.Open` returns the control handle;
`ForAccount(id)` creates a pool whose `AfterConnect` pins `sephira.account_id`, so the
database itself — not a WHERE clause — enforces isolation. The app role must be a
non-superuser (RLS is not applied to superusers); migrations (`pgstore.Migrate`) run as
the owner via `SEPHIRA_PG_ADMIN_DSN`. Full-text search uses a generated `tsvector`
('simple') column with GIN; vectors are stored as `bytea` and ranked in Go (no pgvector
dependency). CI runs the same conformance suite against a Postgres service container.

## Decisions and contracts

- `docs/design.md` — data model, invariants and ADR-1…ADR-8.
- `docs/protocol.md` — the MCP/OAuth/import contract.
- `docs/roadmap.md` — what shipped and what is next.
