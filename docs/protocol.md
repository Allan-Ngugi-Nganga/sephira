# Protocol

The contract between an MCP client and the sephira server. Two transports: stdio
(`sephira mcp`) and stateless Streamable HTTP with OAuth 2.1 (`POST /mcp`).
Anything not written here is not part of the contract.

Status: draft. Changes are additive until v1.0.

## 1. Transports

- *v0.1 — stdio.* The client launches `sephira mcp` as a child process. The server
  opens the SQLite store and serves tools over newline-delimited JSON-RPC. One
  process per client session.
- *v0.3 — Streamable HTTP.* `POST /mcp` on the same origin as the OAuth endpoints,
  required Bearer token. Stateless request handling; the session id is not stored.

Configuration on the server side: `SEPHIRA_DB` (path to SQLite file, default
`~/.local/share/sephira/sephira.db`), `SEPHIRA_CAPTURE` (comma-separated source ids to
enable at startup), `SEPHIRA_SCOPES` (granted scopes, comma or space separated; unset
means all five read scopes plus `propose`), and for hybrid search: the bundled local
model is used by default; `SEPHIRA_EMBED_URL` + `SEPHIRA_EMBED_MODEL` (optional
`SEPHIRA_EMBED_API_KEY`) select an OpenAI-compatible endpoint; `SEPHIRA_EMBED=off`
disables vectors.

Versioning: the server reports `Implementation{Name: "sephira", Version: "0.x.y"}`.
Tool names and field names are stable; new optional fields may be added in a minor
version; removing or renaming a field is a major version. Clients must ignore
unknown fields.

## 2. Identity and auth

- *stdio (v0.1).* The OS user is the identity. The server records the MCP client
  name from `initialize.clientInfo` in the audit log as the `actor`. No token: a
  child process cannot hold a secret its parent cannot read anyway.
- *HTTP (v0.3).* OAuth 2.1 Bearer tokens. See section 5.

## 3. Scopes

Five read scopes. A request may name any subset; a token carries the granted set and
the server never returns content outside it.

| Scope | Contains | Typical use |
| --- | --- | --- |
| `identity` | name, location, education, one-line description | "who is the user" |
| `work` | roles, clients, what shipped, numbers | interview and writing |
| `voice` | writing samples, tone, idioms, things never said | drafting in the user's voice |
| `preferences` | timezone, tools, formatting, standing rules | how to answer |
| `projects` | project names, decisions and why, current status | "what am I working on" |

Plus two write scopes, granted separately: `propose` — may submit facts for
approval (section 4.4); and `sync` — may import episodes, active facts,
boundaries and deletion tombstones into the caller's own store through
`POST /v1/import` (section 7.1).
Neither grants a read scope or a direct write to facts.

Two OpenID Connect scopes grant no memory content: `openid` issues an ID token and
enables `/userinfo`; `profile` adds the display `name` to both. Neither maps to a
read scope (section 5.1). `sync` also maps to no read scope.

Every tool call is scoped; `scopes` in the input is optional and defaults to the
token's granted scopes. Asking for a scope the token does not hold is
`scope_denied` (section 6).

Episodes carry a `scope` column. `sephira capture -scope <scope>` (or `SEPHIRA_SCOPE`)
tags what it writes: a new episode gets `work` when no scope is given, an existing
episode keeps its scope unless a scope is passed explicitly, and an explicit scope
re-tags an episode captured earlier under another one. On stdio the granted set comes
from `SEPHIRA_SCOPES` (unset grants everything). `search_memory` filters hits by the
effective scopes, `get_context` requires the requested scope to be granted, `remember`
requires `propose` plus the claim's scope and the source episode's scope to be granted,
and `get_episode` answers `scope_denied` for an episode outside the granted set.

## 4. Tools

All tools use typed input and structured output. Outputs include `isError` false and
a JSON object in `structuredContent`. Times are RFC 3339 UTC.

### 4.1 `search_memory` (v0.1)

Input:

```json
{
  "query": "retention dashboard read-only",
  "scopes": ["work", "projects"],
  "limit": 5,
  "since": "2026-12-01T00:00:00Z",
  "until": "2026-12-17T00:00:00Z"
}
```

- `query` required, 1 to 200 characters, plain text. The server escapes it for
  FTS5; punctuation never changes the parse.
- `limit` default 5, maximum 20.
- `since`/`until` optional.
- `scopes` optional; defaults to the granted read scopes. Unknown or ungranted names fail
  with `scope_denied`; hits come only from episodes whose scope is in the effective set.

Output:

```json
{
  "query": "retention dashboard read-only",
  "matches": [
    {
      "episode_id": "e_7f3a2c",
      "fact_id": "f_91bd04",
      "text": "Keep the retention dashboard read-only for managers; write actions belong on the Today tab.",
      "source": "claude-code",
      "role": "assistant",
      "ts": "2026-12-15T09:12:40Z",
      "score": 0.87
    }
  ],
  "retrieval": "keyword",
  "truncated": false
}
```

- *No match is not an error*: `matches: []`, `isError: false`. Agents treat that as
  "nothing found", which is the abstain path.
- `text` is a snippet capped at 500 characters. Full text via `get_episode`.
- `score` is 0 to 1 and only comparable within one response; it exists for ordering,
  not for thresholds across versions.
- `truncated` is true when `limit` cut the result set.
- `retrieval` is `keyword` for FTS5 BM25 only, or `hybrid` when an embedding endpoint is
  configured (BM25 + cosine fused by reciprocal rank fusion, k=60). Embedder failures fall
  back to `keyword` and never fail the call.

### 4.2 `get_context` (v0.1)

The "say who I am" call, used at the start of a conversation. No query.

Input: `{"scope": "work", "subject": "current projects", "budget_tokens": 300}`.
`scope` required; `subject` optional; `budget_tokens` default 300, maximum 2000.
`scope_denied` if the scope is not in the granted set.

Output:

```json
{
  "scope": "work",
  "as_of": "2026-12-17T10:00:00Z",
  "facts": [
    {
      "id": "f_91bd04",
      "claim": "Runs Cercle, a guest-retention product for restaurants and hotels in Nairobi.",
      "scope": "work",
      "valid_from": "2026-11-02",
      "source_episode_id": "e_7f3a2c",
      "key": "projects.current",
      "revision": 1,
      "validity": "valid"
    }
  ],
  "boundaries": ["Never mention my salary."],
  "stale_hidden": 0,
  "note": ""
}
```

Rules: facts are active only (superseded ones excluded); the response is cut to fit
`budget_tokens`; if nothing fits, `facts: []` and a plain `note` saying so.
`boundaries` lists every active negative-context rule that applies to the scope (the
scope's own rules plus global ones, in the order added), always in full and not counted
against `budget_tokens` (section 4.6). `validity`
is checked at read time against the source episode: `valid`; `stale` when
`evidence_quote` is no longer found in the episode text; `unverifiable` when the
source episode is missing. Stale and unverifiable facts are not returned in `facts`;
they are counted in `stale_hidden` and named in `note`.

### 4.3 `get_episode` (v0.2)

Input `{"id": "e_7f3a2c"}`. Returns the full episode record (text, source, role,
ts, project, conversation_id, and `commits`: an array of `{hash, repo, ts, subject}`
commits linked to the episode by `sephira link`). `not_found` if unknown;
`scope_denied` if the episode is outside the token's scopes.

### 4.4 `remember` (v0.2)

Proposes a fact for the user to accept. Never writes a fact directly.

Input: `{"claim": "Prefers Go for backend services.", "scope": "preferences", "source_episode_id": "e_7f3a2c"}`.
`claim` 6 to 300 characters; `scope` one of the five; `source_episode_id` must exist.
Optional fields: `key` (stable identity for the fact, max 64 characters), `evidence_quote`
(a verbatim substring of the source episode text, rejected with `invalid_input` when
absent), and `expected_revision` (revision of the active fact with the same scope and
key that this proposal replaces; 0 means none).

If `key` is set and an active fact with the same scope and key exists at a revision
other than `expected_revision`, the call fails with error code `conflict`, naming the
fact id, revision and claim. Re-read with `get_context` and retry with the current
revision. Accepting a keyed proposal supersedes the old fact only when the revision
still matches.

Output: `{"proposal_id": "p_22a9", "status": "pending"}`. A proposal expires after 7
days if unreviewed. Requires the `propose` scope; the claim's `scope` and the source
episode's scope must also be granted read scopes (`scope_denied` otherwise).

### 4.5 Redaction at capture

Episodes pass through a redactor before they are hashed or stored. PEM private keys,
AWS access key ids, GitHub tokens, OpenAI/Anthropic keys, Slack tokens, Google API
keys, JWTs, Bearer tokens, credentials in URLs and secret key/value assignments become
`[REDACTED:<kind>]` in the stored text, the FTS index and every read path
(`search_memory`, `get_episode`, `sephira search`). Redaction is always on. On the
first open of an upgraded binary, rows stored before redaction existed are scrubbed
once: episode ids stay the same, embeddings for changed episodes are dropped (run
`sephira index` to refresh them), and claims and quotes in facts, fact revisions and
proposals are rewritten too.

### 4.6 Boundaries (negative context, v0.10)

Negative context is stored separately from facts. Each boundary is an owner-authored
rule saying what agents must never say about the user, added, listed and removed from
the CLI only (`sephira boundary add "<rule>" [-scope s]`, `list`, `remove <id>`); no
MCP tool writes them. A boundary's scope is one of the five read scopes or empty
(applies everywhere). Boundaries are never indexed in FTS and never returned as facts
or search hits. Every `get_context` and `/bundle` response carries the active rules
for its scope in `boundaries` as strings; removing a rule takes effect on the next
call.

The server guarantees delivery of boundaries in every context payload and that they
never masquerade as facts. It cannot police the model's words (ADR-7).

## 5. OAuth 2.1 (v0.3)

Authorization server endpoints, same origin:

- `GET /.well-known/oauth-protected-resource` (RFC 9728)
- `GET /.well-known/oauth-authorization-server` (RFC 8414)
- `POST /oauth/register` — dynamic client registration (RFC 7591)
- `GET /oauth/authorize` — PKCE S256 required; shows the consent screen
- `POST /oauth/token` — authorization code with PKCE; refresh tokens
- `POST /oauth/revoke` — revoke a token or a grant

Scopes on the wire are `read:identity`, `read:work`, `read:voice`,
`read:preferences`, `read:projects`, `propose`. The consent screen lists each in
plain words with what it allows.

Access token: JWT, EdDSA, lifetime 15 minutes. Claims:

```json
{
  "iss": "https://sephira.example",
  "sub": "usr_01",
  "aud": "https://sephira.example/mcp",
  "client_id": "cli_9f2",
  "scope": "read:work read:projects",
  "grant_id": "gnt_5c1",
  "jti": "tok_aa12",
  "iat": 1797600000,
  "exp": 1797600900
}
```

Refresh token: opaque, 30 days, rotated on use, bound to `grant_id`. Revocation of a
grant invalidates every access and refresh token issued under it; the check runs on
every request, so revocation takes effect on the next call.

Consent sequence:

1. Client registers once (`/oauth/register`), stores its `client_id`.
2. Client sends the user to `/oauth/authorize` with `scope`, `state`, PKCE challenge.
3. User sees plain-language scope list, may deselect, approves.
4. Server redirects with `code`; client exchanges it at `/oauth/token` with the
   verifier; receives access and refresh tokens.
5. Every `/mcp` call carries `Authorization: Bearer <access>`; the server verifies
   signature, expiry, `jti` not revoked, `scope` ⊆ grant.
6. Revoking in the CLI or UI writes `revoked_at` on the grant; step 5 fails with 401
   on the next request.

### 5.1 OpenID Connect (v0.10)

The same server is a minimal OpenID Provider:

- `GET /.well-known/openid-configuration` — discovery document
- `GET /jwks.json` — the Ed25519 public key (`kty` OKP, `crv` Ed25519, `alg` EdDSA);
  `kid` is the RFC 7638 thumbprint and appears in every JWT header
- `GET|POST /userinfo` — Bearer access token with `openid`; returns `{"sub", "name"?}`,
  `name` only when `profile` is granted; a token without `openid` gets 403
  `insufficient_scope`

When the granted scope includes `openid`, `POST /oauth/token` also returns `id_token`:
JWT EdDSA with `iss`, `sub`, `aud` (the client id), `iat`, `exp`, `nonce` (echoed from
the authorize request when present), and `name` when `profile` is granted and the
server has a display name. `openid` and `profile` grant no memory content. `sub` is
`usr_local` in single-user mode and the account id (`usr_…`) in hosted mode, where
`/oauth/authorize` requires a signed-in session.

## 6. Errors

MCP tool errors use `isError: true` and a text content that is a JSON object:

```json
{"code": "invalid_input", "message": "query must be 1 to 200 characters"}
```

Codes: `invalid_input`, `scope_denied`, `not_found`, `conflict`, `rate_limited`, `internal`.
Error messages never contain stored content or another user's data. "Nothing
found" for a search is *not* an error (section 4.1).

## 7. `/bundle` (v0.3)

For voice and realtime clients that cannot run a tool loop: one request at call
start returns a compact context card.

`GET /bundle?scope=work&max_tokens=400` with Bearer token. Response JSON:
`{"as_of": "...", "scope": "work", "facts": [{"id","claim","valid_from"}],
"episodes": [{"id","text","ts","source"}], "boundaries": ["..."], "note": ""}`.
`max_tokens` bounds the facts and episodes text (four runes per token); `boundaries`
is always returned in full outside that budget (section 4.6). Cacheable for 60
seconds.

### 7.1 `POST /v1/import` (v0.11)

Hosted mode (and any account store): a bearer token with the `sync` scope pushes a
local database into the caller's store. Body JSON:

```
{"episodes": [{"id","source","role","ts","text","conversation_id","project","scope"}],
 "facts": [{"id","claim","scope","source_episode_id","valid_from","key","evidence_quote"}],
 "boundaries": [{"id","rule","scope","created_at"}],
 "deleted": [{"id","kind","deleted_at"}]}
```

Any array may be omitted. Each array holds at most 5000 items and the body at most
32 MiB. Import is idempotent by id: a row that already exists is left untouched and
counted as `existing`. Only active facts are imported; fact keys, revisions and
evidence quotes are kept. `deleted` carries tombstones from `sephira forget`
(section 8): `kind` is `episode` or `fact`; deleting an episode also removes the
facts that cite it as their source episode, its embeddings, commit links and pending
proposals. A tombstone for a row that is already gone is harmless. Response:
`{"episodes": {"received","imported","existing"}, "facts": {...}, "boundaries": {...},
"deleted": {"received","deleted"}}` where `deleted` counts tombstones that actually
removed a row. Missing `sync` scope → 403 `scope_denied`. Malformed JSON or an
invalid item → 400 `invalid_input`; items processed earlier in the same request stay
imported. One audit row with `action: "sync"` and the number of new and removed rows
is written per request (no ids).

## 8. Audit record

Every tool call writes one row, whether or not it returned results:
`{seq, ts, actor, action, scope, query_hash, result_ids, result_count, prev_hash, hash}`.
Refused calls are recorded with `action` `search_denied`, `read_denied` or
`propose_denied`, the requested scope and no result ids.
`hash` is SHA-256 over the canonical JSON of the row with `prev_hash` prepended.
Rows are append-only; export with `sephira audit --json`.

Deletion (`sephira forget <episode-id|fact-id>`) removes an episode — with the facts
it sourced, its embeddings, commit links and pending proposals — or a single fact,
and records one row with `action: "forget"`, the removed row's scope and a count;
never the content and never the ids. A content-free tombstone in `tombstones` lets
the next `sync` remove the same rows from a hosted account (section 7.1).

## 9. Client configuration

Copy-paste configurations for every client (Claude Code, Claude Desktop, Cursor, Zed,
Codex CLI, Gemini CLI, Windsurf, Cline, Roo Code, OpenCode, Hermes) are collected in
[`clients.md`](clients.md). The short form:

- Claude Code: `claude mcp add sephira -- sephira mcp`
- Cursor: `mcp.json` → `{"mcpServers": {"sephira": {"command": "sephira", "args": ["mcp"]}}}`
- Codex CLI: `config.toml` → `[mcp_servers.sephira]` with `command = "sephira"`,
  `args = ["mcp"]`
- Hermes: MCP server entry with the same command and args

## 10. Not in this version

Delegation (attenuated tokens an agent may pass on) is defined later, once a client
needs it. Hosted multi-user accounts (`sephira serve -hosted`) shipped in v0.11 and
are described in sections 5 and 7.1.
