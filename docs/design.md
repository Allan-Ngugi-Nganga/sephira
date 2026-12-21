# Design notes

This is a systems document, not an implementation plan. It fixes the boundaries,
the invariants and the failure modes before any code exists.

## 1. Shape of the system

```
  [AI agents]                         [What the user sees]
  Claude Code ─┐                       audit log · consent screens
  Cursor      ─┤                              │
  Codex       ─┼── MCP over HTTP ──►  ┌───────┴────────┐
  Gemini CLI  ─┤   (OAuth token)      │  Access layer  │
  Hermes      ─┘                      │ scopes, tokens │
                                      └───────┬────────┘
                                              │
  ┌───────────── Capture ─────────────┐       │
  │ adapters read local session files  │◄──────┤
  │ gateway logs API traffic (opt-in)  │       │
  └──────────────┬─────────────────────┘       │
                 ▼                             ▼
        ┌──────────────────┐          ┌──────────────────┐
        │  episodes (raw)  │──derive─►│  facts (versioned)│
        └──────────────────┘          └──────────────────┘
                 │                             │
                 └──────── retrieval ◄─────────┘   (scope filter → hybrid
                                                      search → rerank → budget)
```

Five components with one job each:

- *Capture.* One adapter per source. Reads files the agent already writes; stores
  nothing else. Runs locally.
- *Store.* Append-only episodes; derived facts; proposals; audit. One interface,
  two drivers: SQLite (local) and Postgres (hosted).
- *Retrieval.* Given a question, a scope and a token budget, returns ranked facts
  and episode snippets with ids and dates. Can say "nothing".
- *Access.* MCP server (Streamable HTTP + stdio), HTTP `/bundle` for voice and
  non-MCP clients, OIDC "Sign in with context" later.
- *Consent.* OAuth 2.1 with dynamic client registration; scopes; short-lived
  tokens; revocation.

## 2. Data model

- `episodes` — immutable. `id` (hash), `source` (claude-code, cursor, hermes…),
  `conversation_id`, `project`, `role`, `text`, `ts`, `tool_name`, `raw_ref`.
  Append-only; no update, no delete except a full conversation delete.
- `facts` — derived. `id`, `claim`, `scope` (identity|work|voice|preferences|
  projects), `source_episode_id`, `valid_from`, `superseded_by`, `status`
  (active|superseded|rejected).
- `proposals` — facts an agent wants to add; `status` pending|accepted|rejected;
  expires after 7 days.
- `grants` — a user's consent: `client_id`, `scopes`, `created_at`, `revoked_at`.
- `tokens` — `jti`, `grant_id`, `scopes`, `expires_at`, `last_used_at`,
  `revoked_at`. Access tokens 15 minutes; refresh tied to grant.
- `audit` — append-only hash chain: `seq`, `ts`, `actor` (client id), `action`
  (read|search|propose), `scope`, `result_ids`, `prev_hash`, `hash`.

Every query is filtered by `user_id` (and RLS in hosted mode) before anything else.

## 3. Invariants

These must hold in every implementation, and tests exist for each:

1. Episodes are append-only. An episode is never edited.
2. No fact without a source episode. Deleting an episode deletes or orphans every
   fact derived from it.
3. A token's scopes are a subset of its grant's scopes. Attenuation can only
   narrow.
4. Every read is audited, including reads that return nothing.
5. Revocation takes effect on the next request — no cached-access window.
6. Secrets never enter the store. Capture redacts by pattern; there is a test with
   a fake OpenAI key in a message that must not land.
7. A returned bundle never exceeds the token budget and never includes an episode
   outside the requested scope.
8. Nothing leaves the device unless the user configured a hosted mode or an MCP
   client asked for it.

## 4. Systems thinking

*Boundaries.* The system touches three things it does not control: the agents'
  storage formats, the model providers' prompts, and the user's attention. Adapters
  absorb format drift; prompt labelling ("facts, not instructions") absorbs the
  provider; the consent screen is the only place the user has to think.

*Feedback loops.*

- *The eval loop.* A fixed set of 50 real questions with known answers. Every
  change to retrieval is measured against it. Without this, "accuracy" is opinion.
- *The proposal loop.* Agents propose facts; the user approves or rejects; rejected
  proposals become training data for extraction thresholds. The store gets cleaner
  with use, the opposite of rot.
- *The usage loop.* Which facts get returned and which get ignored tells the
  ranker what matters. This is the only place personalisation is allowed.
- *The trust loop.* Open code plus visible audit plus revocable tokens make the
  next person more likely to connect. Trust compounds; a single leak breaks it
  permanently.

*Leverage points.* The token model (scope + expiry + revocation) is the smallest
  change that makes every other guarantee possible. The episode/fact split is the
  second: it lets raw truth stay untouched while interpretation improves.

*Second-order effects.*

- If this works, the vendors have a reason to block it or copy it. The defence is
  being a neutral open protocol, not a feature in any one client.
- A universal "everything" store is a liability magnet. Local-first is a product
  decision and a survival decision at once.
- If capture is too easy, users will forget what is captured. The capture list must
  be visible and toggleable per source.

## 5. Failure modes and mitigations

- *Stale facts.* Facts carry `valid_from`; retrieval prefers recent; the bundle
  shows dates; superseded facts are excluded by default.
- *Contradiction.* Both facts exist; the newer is active, the older superseded,
  with a link; agent may report "you said X on the 3rd and Y on the 12th".
- *Retrieval returns the wrong thing.* Precision over recall; confidence threshold;
  abstain returns "nothing found"; eval set catches regressions.
- *Prompt injection stored in an episode.* Context returned is labelled as data,
  never instructions; extraction ignores imperative content; audit shows the
  episode id.
- *Token theft.* 15-minute expiry; refresh bound to grant; revocation list checked
  per request; audit shows unusual reads.
- *Adapter breakage after an upstream release.* Fixture tests per adapter; an
  adapter that cannot parse a newer schema fails loudly and is paused, not silent.
- *Runaway capture (disk).* Per-source size cap, retention setting, capture can be
  paused per source.
- *Deletion request.* Delete conversation → episodes gone, derived facts removed,
  audit keeps the deletion event without content.

## 6. Threat model, briefly

- *Adversary:* a malicious MCP client or a compromised agent asking for more than
  it was granted; someone with access to the machine; a stolen token.
- *Not defended against at v0.1:* a fully compromised OS account, a coerced user.
- *Controls:* scopes per token, per-request audit, short expiry, local encryption
  at rest, secrets redaction, no network listener beyond localhost by default.

## 7. Decisions (ADR summary)

- *ADR-1 Local-first.* SQLite with an encrypted-at-rest option; hosted Postgres
  later. Rejected: cloud-only from day one (trust and liability).
- *ADR-2 Two layers: episodes and facts.* Rejected: facts only (loss of truth),
  embeddings only (no provenance, no correction).
- *ADR-3 MCP as the primary surface.* Rejected: custom SDK-first (needs vendor
  adoption). SDK and OIDC come later on the same store.
- *ADR-4 Go with SQLite, Postgres driver behind one interface.* Rejected:
  Node/TypeScript (heavier runtime for infrastructure; the MCP Go SDK is fine).
- *ADR-5 OAuth 2.1 + DCR, short-lived JWT EdDSA.* Rejected: long-lived API keys
  (no revocation story, no per-agent scope).
- *ADR-6 OpenID Connect on the same authorization server.* `openid` and `profile`
  scopes, `id_token`, discovery, JWKS and `/userinfo` reuse the OAuth server and its
  EdDSA key; no separate identity system. Rejected: a separate IdP (second consent
  surface, second token store) and third-party sign-in (the payload is the user's
  context, not someone else's identity).
- *ADR-7 Negative context as boundaries, not facts.* Owner-authored rules live in
  their own `boundaries` table, are never FTS-indexed and never appear as facts or
  search hits; they are always delivered in `get_context` and `/bundle` outside the
  token budget. The server guarantees delivery, not the model's compliance. Rejected:
  negative facts mixed into `facts` (retrieval would return or rank them) and
  prompt-only rules (no audit, no removal, leaked as content).
- *ADR-8 Hosted isolation is one SQLite file per account behind a control DB.*
  Accounts, sessions and the OAuth tables live in a control database; an account's
  episodes, facts, boundaries and audit live in `<data-dir>/users/<id>/sephira.db`.
  Rejected for now: `user_id` columns plus RLS in one shared database (needs
  Postgres; the file boundary is simpler to reason about and to export). Postgres +
  RLS stays the scale path (ADR-1).

## 8. Scale assumption

One person: tens of thousands of episodes, thousands of facts. SQLite with FTS5
and int8 vectors is comfortable in one file. Hosted: Postgres with pgvector and
RLS, stateless API behind a tunnel; horizontal by adding replicas.
