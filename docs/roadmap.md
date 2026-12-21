# Roadmap

Version numbers describe the demo, not the ambition. Each version must be
demonstrable in under a minute.

## Shipped

### v0.1 — one memory, two agents

- [x] Go module, MCP server over stdio
- [x] SQLite store with migrations: episodes, facts, audit
- [x] Capture adapters: Claude Code, Hermes
- [x] Tools: `search_memory`
- [x] stdio trust: the OS user is the identity, client name recorded in audit
- [x] Audit log written on every read
- [x] A question answered end to end: "what am I working on?"

### v0.2 — retrieval quality, more sources

- [x] Adapters: Codex CLI, Gemini CLI, Cline, Roo Code, Cursor, OpenCode, Windsurf (fixtures; real-file checks pending on macOS, issue #28)
- [x] Tool: `get_context`
- [x] Hybrid search: FTS5 + embeddings via an OpenAI-compatible endpoint (bundled local model still open)
- [x] Facts derivation and `remember` proposals with approval
- [x] `get_episode`, fact revisions, evidence quotes, commit links

### v0.3 — a real consent system

- [x] OAuth 2.1 with dynamic client registration over Streamable HTTP (shipped in v0.10.0)
- [x] Scope picker, grants, revocation, token expiry
- [x] `/bundle` endpoint for voice and non-MCP clients
- [x] Minimal audit view (`sephira audit`)
- [x] Secret redaction, scope enforcement, refusal audit rows

### v0.9 / v0.10 — transport, OIDC and negative context

- [x] `POST /mcp` stateless Streamable HTTP with bearer tokens
- [x] OpenID Connect layer: discovery, JWKS, `id_token`, `/userinfo`
- [x] Negative context: `boundaries` table, CLI, delivered in `get_context` and `/bundle`
- [x] ADR-6 (OIDC on the OAuth server) and ADR-7 (boundaries, not facts)

### v0.11 — hosted accounts and sync

- [x] Accounts (argon2id) and hashed 30-day sessions; `/signup`, `/login`, `/logout`
- [x] Session-gated consent; grants belong to the account; tokens carry the account id as `sub`
- [x] One SQLite store per account under `<data-dir>/users/<id>/sephira.db`
- [x] `sephira sync` / `POST /v1/import` with the `sync` scope, idempotent by id
- [x] Deploy behind Caddy/TLS on a real domain with backups whose key stays off-box
  (`https://sephira.ngugi.work`, daily encrypted backup of the control DB, per-account
  stores and signing key; image `sephira:0.11.0`)
- [x] Public provider smoke test over OIDC against `https://sephira.ngugi.work`
  (`scripts/oidc-smoke.py`: discovery, JWKS, DCR, signup/session, PKCE consent, token
  with the `id_token` verified against the JWKS, userinfo, `/bundle`, `/mcp`, refresh
  rotation — 19/19)
- [ ] "Continue with your context" demo with an off-the-shelf OIDC client

### v0.12 — real Antigravity data and the demo

- [x] Google Antigravity capture adapter (tenth source: `conversation_summaries.db` +
  `brain/<id>/.system_generated/logs/transcript_full.jsonl`), verified on real files
  (macOS, IDE 2.8.0: 28 transcripts → 1,063 episodes; rerun adds 0)
- [x] Capture checkpoints are per database (`<db path>.checkpoints/`), so a second
  database imports instead of inheriting another's "already imported" marks
- [x] 32-second demo clip in the README (`docs/demo.gif` + `docs/demo.mp4`):
  capture → Claude Desktop calls `search_memory` → `sephira audit` shows the read
- [x] Hosted audit page (`GET /audit`, session-gated, last 200 rows of the account's own
  chain) linked from the home page (v0.13.0)

### v0.13 – v0.15 — hosted audit page, forgetting, CLI hardening

- [x] Hosted audit page at `/audit`; `scripts/oidc-smoke.py` (19/19 against the hosted
  provider); hosted provider redeployed through v0.15.0
- [x] `sephira forget` (episode or fact) with content-free tombstones and sync deletion
  propagation (v0.14.0, issue #83)
- [x] CLI hardening (v0.15.0): `audit -verify`, `search -scope/-since/-until`,
  `doctor -json`, `capture -dry-run` (issues #67, #69, #70, #71)
- [x] Site moved to `https://ngugi.work/sephira/` with a project page at
  `https://ngugi.work/projects/sephira`; GitHub About links the site
- [x] Launch-ready repo: README (why, works with, demo), CI badge, issue templates,
  Discussions, topics, eight `good first issue` items, history rewritten to
  milestone commits

## Next

- Verify the remaining fixture-only adapters on real files (Cursor, Codex CLI, Gemini
  CLI, Cline, Roo Code, Windsurf, OpenCode) — issue #28
- "Continue with your context" demo with an off-the-shelf OIDC client (the scripted
  OIDC flow already passes against the hosted provider)
- ~~Bundled local embedding model~~ — shipped (issue #82): `internal/embed/local` (potion-base-8M int8, offline, default)
- ~~Deletion (`sephira forget`) and tombstone propagation on sync~~ — shipped in v0.14.0 (issue #83)
- ~~Hosted mode at scale: Postgres + RLS behind the same interface~~ — shipped (#84): `internal/pgstore`, opt-in `-store postgres`
- Good first issues: none open from the original batch — #66 (client guide,
  `docs/clients.md`) and #73 (architecture page, `docs/architecture.md`) shipped

## Later, only if users ask

- Zed (LMDB), VS Code Copilot
- OS-level fallback capture for cloud-only agents
- SDK for apps
- Delegation: attenuated tokens an agent may pass to another agent
- Team mode: shared org context with per-person scopes

## Non-goals for the whole project

- Being a chat app, a model or an agent
- Storing secrets
- Capturing other people's conversations
- Any feature that hides from the user what was captured or shared
