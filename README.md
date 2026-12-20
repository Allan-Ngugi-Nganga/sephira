# sephira

[![Go 1.27](https://img.shields.io/badge/go-1.27-00ADD8.svg)](go.mod)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

**Memory that belongs to you, not to whichever AI app you are in.**

Every coding agent starts by not knowing you. You re-explain your stack, your
decisions, the brief you gave the other agent this morning, and what each one
learns stays locked inside it. sephira captures the conversations that Claude Code,
Cursor, Codex, Hermes and the rest already write to disk, keeps them in one local
store, and hands any MCP client a scoped slice of it, with an audit trail and a way
to revoke.

Status: **working prototype.** Capture, search, facts, audit and the MCP server run
end to end. See [What works today](#what-works-today) for what is real and what is
still fixture-only.

## Try it in a minute

```sh
make build                                       # static binary, no CGO, -> bin/sephira
bin/sephira capture -source all -db ./sephira.db   # import what is on this machine
```

Prebuilt binaries for Linux, macOS and Windows are on the
[Releases](https://github.com/Allan-Ngugi-Nganga/sephira/releases) page. They are
unsigned, so on macOS clear the quarantine flag once after downloading:

```sh
xattr -d com.apple.quarantine ./sephira
```

Connect it to any MCP client. Claude Code:

```sh
claude mcp add sephira -e SEPHIRA_DB=$PWD/sephira.db -- $PWD/bin/sephira mcp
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
| Codex, Gemini CLI, Cline, Roo Code, Cursor, Windsurf, OpenCode | synthetic fixtures only; real-file verification pending |
| Scope filtering | accepted but not enforced yet (episodes have no scope column) |
| Embeddings / semantic search | not yet: FTS5 keyword search only |

## Commands

```
sephira mcp
sephira doctor
sephira capture [-source claude-code|codex|cursor|gemini|hermes|cline|roo|windsurf|opencode|all]
               [-db path] [-checkpoint-dir dir]
sephira audit [-json] [-db path]
sephira review [-db path] [accept <id> | reject <id>]
sephira search [-db path] [-limit n] [-json] <query>
```

Defaults: database `~/.local/share/sephira/sephira.db` (or `SEPHIRA_DB`), checkpoints in
`~/.local/share/sephira/`. Adapter paths can be overridden with `SEPHIRA_CLAUDE_DIR`,
`SEPHIRA_CODEX_DIR`, `SEPHIRA_GEMINI_DIR`, `SEPHIRA_CURSOR_DIR`, `SEPHIRA_WINDSURF_DIR`,
`SEPHIRA_HERMES_DB`, `SEPHIRA_OPENCODE_DB`, `SEPHIRA_CLINE_DIR`, `SEPHIRA_ROO_DIR`.

`sephira doctor` prints where each capture source looks for history, whether that path
exists and how many session files it holds — run it first when a capture reports zero.
`sephira capture -source all` keeps going when one source fails: the failed source prints an
error line and the rest still capture.

## Docs

- [`docs/problem.md`](docs/problem.md) — the problem and non-goals
- [`docs/design.md`](docs/design.md) — data model, invariants, failure modes, ADRs
- [`docs/protocol.md`](docs/protocol.md) — tools, scopes, tokens, errors
- [`docs/capture-matrix.md`](docs/capture-matrix.md) — where each agent stores history
- [`docs/roadmap.md`](docs/roadmap.md) — v0.1 to v0.3
- [`AGENTS.md`](AGENTS.md) and [`CONTRIBUTING.md`](CONTRIBUTING.md) — how to work here

## Licence

Apache-2.0. See [`LICENSE`](LICENSE).
