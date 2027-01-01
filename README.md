# sephira

**English** · [简体中文](docs/i18n/README.zh-CN.md) · [日本語](docs/i18n/README.ja.md) · [Español](docs/i18n/README.es.md)

**Memory that belongs to you, not to whichever AI app you are in.**

![Sephira in 32 seconds: capture Antigravity's history, a fresh Claude chat answers from it with search_memory, and the read shows up in sephira audit](docs/demo.gif)

_32 seconds, silent. `sephira capture -source antigravity` imports 1,077 episodes from
Google Antigravity's transcripts; a new Claude chat calls `search_memory` and answers
from them; `sephira audit` shows the read on the record. Prefer video?
[`docs/demo.mp4`](docs/demo.mp4)._

[![Indexed on TensorBlock MCP Index](https://mcp-index.tensorblock.co/v1/servers/github-allan-ngugi-nganga-sephira-1a7e2a1a/badge.svg)](https://www.tensorblock.co/mcp/servers/github-allan-ngugi-nganga-sephira-1a7e2a1a)


[![CI](https://github.com/Allan-Ngugi-Nganga/sephira/actions/workflows/ci.yml/badge.svg)](https://github.com/Allan-Ngugi-Nganga/sephira/actions/workflows/ci.yml)
[![Go 1.27](https://img.shields.io/badge/go-1.27-00ADD8.svg)](go.mod)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![mcptry](https://mcptry.com/badge/io.github.Allan-Ngugi-Nganga/sephira)](https://mcptry.com/servers/io.github.Allan-Ngugi-Nganga/sephira)
[![Listed on mcpservers.org](https://mcpservers.org/badge.svg)](https://mcpservers.org/servers/allan-ngugi-nganga/sephira)
[![Sephira — listed on Serverdex](https://serverdex.io/brand/badge.svg)](https://serverdex.io/server/io-github-allan-ngugi-nganga-sephira?utm_source=badge)

Every coding agent starts by not knowing you. You re-explain your stack, your
decisions, the brief you gave the other agent this morning, and what each one
learns stays locked inside it. sephira captures the conversations that Claude Code,
Cursor, Codex, Hermes and the rest already write to disk, keeps them in one local
store, and hands any MCP client a scoped slice of it, with an audit trail and a way
to revoke.

Status: **v0.18.1.** Capture, search, facts, consent (OAuth 2.1 + OIDC), negative
context, hosted accounts, sync and forgetting run end to end.

**Website:** <https://ngugi.work/sephira/> · **Hosted provider:** <https://sephira.ngugi.work> See
[What works today](#what-works-today) for what is real and what is still fixture-only.

## Works with

Any MCP client works: Claude Code, Claude Desktop, Cursor, Codex CLI, Gemini CLI,
Hermes, Cline, Roo Code, Windsurf, OpenCode, Zed.

History capture is implemented for ten tools. Real-file checks exist for Antigravity
(28 transcripts → 1,063 episodes), Hermes (6,456 episodes), Claude Code (real message
files from the `claude-code-log` corpus), Gemini CLI (one real chat file from a
fork) and OpenCode (Windows, 1.15.7: 13 episodes). Codex CLI, Cursor, Cline,
Roo Code and Windsurf are fixture-tested only: treat them as experimental until
issue #28 confirms them on real files.
Claude Desktop and Zed are MCP clients only (no capture).

## Try it in a minute

```sh
curl -fsSL https://raw.githubusercontent.com/Allan-Ngugi-Nganga/sephira/main/scripts/install.sh | sh
sephira capture -source all -db ./sephira.db   # import what is on this machine
```

The installer puts the latest prebuilt binary in `~/.local/bin` (Linux and macOS;
`INSTALL_DIR=/some/dir` picks another place) and clears macOS's quarantine flag.
Windows users download `sephira-windows-amd64.exe` from
[Releases](https://github.com/Allan-Ngugi-Nganga/sephira/releases). With a Go
toolchain: `go install github.com/Allan-Ngugi-Nganga/sephira/cmd/sephira@latest`.
From a clone: `make build` (static, no CGO, → `bin/sephira`).

Connect it to any MCP client — copy-paste config for each is in
[`docs/clients.md`](docs/clients.md). Claude Code (swap `sephira` for
`$PWD/bin/sephira` if you built from a clone):

```sh
claude mcp add sephira -e SEPHIRA_DB=$PWD/sephira.db -- sephira mcp
```

That grants all five read scopes plus `propose`. To connect it with less access,
pass only what the client needs, for example:

```sh
claude mcp add sephira -e SEPHIRA_DB=$PWD/sephira.db -e SEPHIRA_SCOPES=work -- sephira mcp
```

Cursor (`mcp.json`):

```json
{"mcpServers": {"sephira": {"command": "/abs/path/bin/sephira", "args": ["mcp"],
                            "env": {"SEPHIRA_DB": "/abs/path/sephira.db"}}}}
```

Then, in a fresh chat with no prior context, ask: *"what am I working on?"* The
agent calls `search_memory` and answers from what you said in another agent.

A real run from this machine (Hermes history):

```
$ bin/sephira capture -source hermes -db ./sephira.db
hermes: 6456 new episodes
$ bin/sephira capture -source hermes -db ./sephira.db
hermes: 0 new episodes
```

## Why not just another memory server

Most memory tools for agents answer "what did we talk about?". Sephira also answers
*"who is allowed to know it, and can I prove what was read?"*

- *Scopes on every turn* — five read scopes; the granted set travels with the token,
  and an out-of-scope request returns `scope_denied` and is recorded.
- *Consent you can read and revoke* — OAuth 2.1 with dynamic client registration,
  PKCE S256 and a plain-language consent screen where scopes can be deselected;
  revoking a grant invalidates its access and refresh tokens on the next request.
- *Receipts* — every tool call writes a hash-chained audit row, refusals included.
- *Negative context* — boundaries (*"never mention …"*) live apart from facts, are
  never searchable and travel with every context payload.
- *Facts with provenance* — revisions, evidence quotes checked at read time, and
  agent proposals that need your approval.
- *Local-first* — one static Go binary, one SQLite file, no CGO, no cloud dependency;
  the hosted provider is the same binary with accounts.

## What it does

- *Capture* reads the session files agents already write (JSONL, SQLite). Nothing
  is scraped and nothing leaves the machine.
- *Remember*: raw episodes are append-only; facts are derived, versioned and linked
  to the episode they came from. Agents propose facts; only you accept them.
- *Serve*: an MCP server over stdio with `search_memory`, `get_context` and
  `remember`, with an audit row for every call.
- *Control*: `sephira review` lists pending proposals and accepts or rejects them;
  `sephira audit -json` shows every read.

## What works today

| Part | State |
| --- | --- |
| SQLite store, FTS5 search, migrations | working |
| MCP stdio server: `search_memory` | working, tested end to end |
| `get_context`, `remember` (proposals) | working, tested |
| Audit table, SHA-256 hash chain | working; every search, get_context and remember writes a row |
| `sephira capture`, `sephira audit`, `sephira review` | working |
| Hermes adapter | verified on real data: 6,456 episodes from `state.db` |
| Claude Code adapter | verified on real message files from the `claude-code-log` corpus |
| Gemini CLI | verified on a real chat file from a Gemini CLI fork (model-named message types) |
| OpenCode adapter | verified on a real SQLite database (Windows, OpenCode 1.15.7: 13 episodes; search hit) |
| Codex, Cline, Roo Code, Cursor, Windsurf | synthetic fixtures only; real-file verification pending |
| Antigravity (desktop app 2.x / IDE / agy CLI) | verified on real files (macOS, Antigravity IDE 2.8.0: 28 transcripts → 1,063 episodes): reads `~/.gemini/antigravity*`, workspace from `conversation_summaries.db`, turns from `brain/<id>/.system_generated/logs/transcript_full.jsonl` (USER_INPUT → user, PLANNER_RESPONSE → assistant) |
| Scope enforcement | episodes carry a `scope` (`sephira capture -scope`; new episodes default to `work`, existing ones keep their scope unless re-tagged explicitly); the MCP server's granted scopes come from `SEPHIRA_SCOPES` (unset grants all five + `propose`); results are filtered, out-of-scope calls fail with `scope_denied`, and refusals are audited as `*_denied` |
| Secret redaction | always on: keys, tokens, JWTs, bearer and URL credentials, `password=`-style pairs become `[REDACTED:<kind>]` before hashing, storing and FTS indexing; rows captured before redaction existed are scrubbed once on first open (ids kept, stale embeddings dropped for `sephira index`, fact/proposal claims and quotes included) |
| Hybrid search | FTS5 BM25 plus embeddings fused with RRF; the bundled local model (`local/potion-base-8M`) is the default, `SEPHIRA_EMBED_URL`/`SEPHIRA_EMBED_MODEL` select an HTTP endpoint, `SEPHIRA_EMBED=off` turns vectors off (keyword-only) |
| Fact integrity | keyed facts carry immutable `fact_revisions`; a stale `expected_revision` is refused with error code `conflict`; `evidence_quote` is checked on read and stale/unverifiable facts are hidden from `get_context` |
| Commit links | `sephira link` (also run after capture) links git commits within 2 minutes before to 20 minutes after an episode; `get_episode` returns them |
| OAuth 2.1 + HTTP transport | `sephira serve` exposes OAuth 2.1 (dynamic client registration, PKCE S256 consent screen, 15-minute EdDSA access tokens, rotating 30-day refresh tokens, revocation), `POST /mcp` over stateless Streamable HTTP and `GET /bundle` behind a bearer token; grants are managed with `sephira grants list` / `sephira grants revoke <id>` |
| OpenID Connect | the same server is a minimal OpenID Provider: `/.well-known/openid-configuration`, `/jwks.json` (Ed25519, RFC 7638 `kid`), `openid` and `profile` scopes, `id_token` with `nonce` and optional `name`, `/userinfo` |
| Negative context | owner-authored rules for what agents must never say, in their own `boundaries` table: never FTS-indexed, never returned as facts or search hits, always delivered in `get_context.boundaries` and `/bundle.boundaries`; managed with `sephira boundary add "<rule>" [-scope s]` / `list` / `remove <id>` |
| Hosted multi-account | `sephira serve -hosted`: `/signup`, `/login`, `/logout` and a home page; argon2id accounts, hashed 30-day sessions (HttpOnly, SameSite=Lax); `/oauth/authorize` needs a session, grants belong to the account and tokens carry its id as `sub`; each account's memory is `<data-dir>/users/<id>/sephira.db`; `sephira sync` pushes local episodes, active facts and boundaries to `POST /v1/import` (`sync` scope) |

## Commands

```
sephira mcp
sephira serve [-db path] [-addr 127.0.0.1:7837] [-issuer URL] [-key path] [-name "Display Name"]
sephira serve -hosted [-data-dir dir] [-db control.db] [-addr addr] [-issuer URL]   # multi-account mode
sephira grants [-db path] [list | revoke <id>]
sephira boundary add "<rule>" [-scope identity|work|voice|preferences|projects] [-db path]
sephira boundary list [-db path]
sephira boundary remove <id> [-db path]
sephira account add <email> [-name "Display Name"] [-db path]   # bootstrap for hosted mode; password on stdin
sephira account list [-db path]
sephira sync -server https://memory.example [-token-file path] [-db local.db] [-batch 500]
sephira forget <episode-id|fact-id> [-db path]
sephira export -out bundle.json [-db path]
sephira import -in bundle.json [-db path]
sephira doctor [-json]
sephira capture [-source claude-code|codex|cursor|gemini|hermes|cline|roo|windsurf|opencode|antigravity|all]
               [-db path] [-checkpoint-dir dir] [-scope identity|work|voice|preferences|projects] [-dry-run]
sephira audit [-json] [-verify] [-db path]
sephira review [-db path] [accept <id> | reject <id>]
sephira search [-db path] [-limit n] [-json] [-scope s] [-since RFC3339] [-until RFC3339] <query>
sephira index [-db path] [-batch n]
sephira link [-db path] [-since RFC3339]
sephira version [-json]
sephira completion <bash|zsh|fish>
```

Shell completion: add `source <(sephira completion bash)` to `~/.bashrc`, or
`source <(sephira completion zsh)` to `~/.zshrc` after `compinit`. For fish, run
`sephira completion fish > ~/.config/fish/completions/sephira.fish`.

Defaults: database `~/.local/share/sephira/sephira.db` (or `SEPHIRA_DB`), checkpoints in
`<db path>.checkpoints/` (one set per database; override with `-checkpoint-dir`). Adapter paths can be overridden with `SEPHIRA_CLAUDE_DIR`,
`SEPHIRA_CODEX_DIR`, `SEPHIRA_GEMINI_DIR`, `SEPHIRA_CURSOR_DIR`, `SEPHIRA_WINDSURF_DIR`,
`SEPHIRA_HERMES_DB`, `SEPHIRA_OPENCODE_DB`, `SEPHIRA_CLINE_DIR`, `SEPHIRA_ROO_DIR`,
`SEPHIRA_ANTIGRAVITY_DIR` (default `~/.gemini/antigravity`; the other surfaces
`antigravity-ide` and `antigravity-cli` are scanned when present).
Hybrid search works out of the box: a bundled offline embedding model
(`potion-base-8M`, Model2Vec, int8, MIT — adds about 7.7 MB to the binary) embeds text with no
network and no configuration; run `sephira index` once to embed existing episodes. To use an
OpenAI-compatible endpoint instead (e.g. Ollama at `http://localhost:11434/v1`), set
`SEPHIRA_EMBED_URL` and `SEPHIRA_EMBED_MODEL` (plus optional `SEPHIRA_EMBED_API_KEY`); set
`SEPHIRA_EMBED=off` for keyword-only search. `sephira link` attaches git commits to episodes
from the episode's project directory.
Scopes: `SEPHIRA_SCOPE` sets the default capture scope (also `-scope`), and `SEPHIRA_SCOPES`
restricts what the MCP server may return over stdio (default: all five read scopes plus `propose`).
Over HTTP the granted scopes come from the bearer token's grant, not from `SEPHIRA_SCOPES`.

`sephira serve` listens on loopback by default; `/healthz` is open, `/mcp` and `/bundle` need an
OAuth access token. The Ed25519 signing key is created at `<db dir>/oauth-signing.key` (0600).
`sephira grants list` shows each grant with its scopes, label and client; `sephira grants revoke
<id>` invalidates its access and refresh tokens on the next request.

Hosted mode (`sephira serve -hosted`): the same server also serves `/signup`, `/login`,
`/logout`, a home page and `/audit` (the signed-in account's own audit log, last 200 rows). Accounts, sessions and the OAuth tables live in the `-db`
control database; each account's memory is one SQLite file under
`<data-dir>/users/<account id>/sephira.db` (default data dir: `<db dir>/hosted`).
`/oauth/authorize` requires a signed-in session (otherwise it redirects to
`/login?next=…`), grants belong to the account, and tokens carry the account id as `sub`.
Sessions are HttpOnly, SameSite=Lax cookies (Secure when the issuer is https), stored
as SHA-256 hashes, 30 days; login attempts are limited to 10 per 15 minutes per client.
Bootstrapping without the pages: `sephira account add <email> -name "…"` on the control
database.

Hosted mode on Postgres (opt-in): `sephira serve -hosted -store postgres` with `SEPHIRA_PG_DSN` (the application role's DSN) and optionally `SEPHIRA_PG_ADMIN_DSN` (runs the idempotent schema + RLS migration at startup). Control tables (accounts, sessions, OAuth) are shared; every data table carries `account_id` and is guarded by `FORCE ROW LEVEL SECURITY` with a policy on `current_setting('sephira.account_id')` — each account's pool pins that setting on connect, so a query cannot read another account's rows. Connect the app as a non-superuser role (e.g. `sephira_app`); tables are created by the database owner via `-pg-admin-dsn`. SQLite remains the default.

Pushing a local database into a hosted account: the account signs an app in with the `sync`
scope (plus any read scopes it wants), and `sephira sync -server <host>` sends episodes,
active facts, boundaries and deletion tombstones in batches to `POST /v1/import`. The token
comes from `$SEPHIRA_TOKEN` or `-token-file`. Import is idempotent by id, so re-running sync
only adds what is new; one audit row `sync` is written per request. `sephira forget
<episode-id|fact-id>` removes a row locally (an episode takes its derived facts, embeddings,
links and pending proposals with it), leaves a content-free tombstone and an audit row with
`action: "forget"` (scope and count only, no content, no ids), and the next sync removes the
same rows in the hosted account.

With `openid` in the grant the token endpoint also returns an `id_token` (`sub`, `aud`,
`nonce`; `name` when `profile` is granted and `-name` was set); `GET /userinfo` returns the
same identity. Boundaries are negative context: `sephira boundary add "Never mention my
salary."` stores a rule that every `get_context` and `/bundle` response carries in
`boundaries`, outside the token budget. The server guarantees the rule is delivered and
never treated as a fact; it cannot make a model obey it.

`sephira export -out bundle.json` writes every episode, active fact and non-revoked boundary to
a `0600` JSON file (`{"version":1,"episodes":[...],"facts":[...],"boundaries":[...]}`) and
`sephira import -in bundle.json -db new.db` loads it into another database, idempotent by id
(a second import adds nothing). `sephira doctor` prints where each capture source looks for history, whether that path
exists and how many session files it holds — run it first when a capture reports zero; `-json`
gives the same rows as JSON (`name`, `path`, `exists`, `files`, `error?`). `sephira audit
-verify` walks the audit hash chain and reports `audit chain ok, N rows` or the first broken
seq (exit 1). `sephira capture -dry-run` parses and counts episodes per source against a
throwaway database, writing nothing and leaving checkpoints alone. `sephira search` accepts
`-scope` (one of the five, or comma-separated) and `-since`/`-until` (RFC3339).
`sephira capture -source all` keeps going when one source fails: the failed source prints an
error line and the rest still capture.

## Docs

- [`docs/problem.md`](docs/problem.md) — the problem and non-goals
- [`docs/design.md`](docs/design.md) — data model, invariants, failure modes, ADRs
- [`docs/architecture.md`](docs/architecture.md) — components, a scoped read end to end, the audit chain
- [`docs/protocol.md`](docs/protocol.md) — tools, scopes, tokens, errors
- [`docs/clients.md`](docs/clients.md) — copy-paste config for every MCP client
- [`docs/capture-matrix.md`](docs/capture-matrix.md) — where each agent stores history
- [`docs/roadmap.md`](docs/roadmap.md) — shipped versions and what is next
- [`AGENTS.md`](AGENTS.md) and [`CONTRIBUTING.md`](CONTRIBUTING.md) — how to work here

## Contributing

Contributions are welcome; read [`CONTRIBUTING.md`](CONTRIBUTING.md) first. Good
starting points are labelled `good first issue` — capture adapters, client guides and
small CLI features. Questions, ideas and "it broke" reports: open an issue or a
Discussion.

Contributing with a coding agent? Point it at `AGENTS.md`, `docs/capture-matrix.md`
and the issue you picked. It has the build and test commands, the invariants and the
adapter contract.

## Licence

Apache-2.0. See [`LICENSE`](LICENSE).
