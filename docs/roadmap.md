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
- [ ] Deploy behind Caddy/TLS on a real domain, backups with the key off-box, smoke test with a real OIDC client (issue #57, slice 5)

## Next

- Public provider smoke test with a standard OIDC client and a "Continue with your context" demo
- Audit page (CLI is done)
- Bundled local embedding model
- Hosted mode at scale: Postgres + RLS behind the same interface
- Deletion/tombstone propagation on sync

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
