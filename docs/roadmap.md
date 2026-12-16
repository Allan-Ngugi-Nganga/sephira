# Roadmap

Version numbers describe the demo, not the ambition. Each version must be
demonstrable in under a minute.

## v0.1 — one memory, two agents

Goal: a developer with Claude Code and Hermes sees one memory answer from the
other agent's history.

- [x] Go module, MCP server over stdio (HTTP in v0.3)
- [x] SQLite store with migrations: episodes, facts, audit
- [x] Capture adapter: Claude Code JSONL (with fixtures)
- [x] Capture adapter: Hermes sessions
- [x] Tools: `search_memory`
- [x] stdio trust: the OS user is the identity, client name recorded in audit (OAuth in v0.3)
- [x] Audit log written on every read
- [x] A question answered end to end: "what am I working on?"

Not in v0.1: OAuth, hosted mode, write-back, embeddings (keyword search first).

## v0.2 — retrieval quality, more sources

- Adapters: Codex CLI, Gemini CLI, Cline, Roo Code
- Tool: `get_context`
- Hybrid search: FTS5 + local embeddings (BGE-small via ONNX)
- Reranker once facts exceed a few hundred
- Facts derivation job and `remember` proposals with approval
- The 50-question eval set committed as a test
- Abstain path with a test that expects "I don't know"
- Cursor adapter (SQLite, version probe)

## v0.3 — a real consent system

- OAuth 2.1 with dynamic client registration over Streamable HTTP
- Scope picker, grants, revocation, token expiry
- `/bundle` endpoint for voice and non-MCP clients
- Minimal audit view (CLI first, then a page)
- OpenCode, Windsurf adapters
- Hosted mode: Postgres + RLS, same interface

## Later, only if users ask

- Zed (LMDB), VS Code Copilot
- OS-level fallback capture for cloud-only agents
- SDK for apps, "Sign in with your context" (OIDC)
- Delegation: attenuated tokens an agent can pass to another agent
- Team mode: shared org context with per-person scopes

## Non-goals for the whole project

- Being a chat app, a model or an agent
- Storing secrets
- Capturing other people's conversations
- Any feature that hides from the user what was captured or shared
