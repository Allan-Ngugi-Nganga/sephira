# AGENTS.md

Rules for any coding agent (or human) working in this repository. Read this, then
the docs it points to, before changing anything.

## What this is

A local-first memory service for coding agents: capture conversations that agents
already write to disk, derive a versioned memory, and serve scoped slices over MCP.

## Read first

1. `docs/problem.md` — who this is for, non-goals
2. `docs/design.md` — data model, invariants, failure modes, ADRs
3. `docs/architecture.md` — packages, a scoped read end to end, the audit chain
4. `docs/protocol.md` — the contract: tools, scopes, errors, auth
5. `docs/roadmap.md` — what is in the current version

The protocol and the invariants in `docs/design.md` §3 are the contract. Do not
change either without an ADR in `docs/design.md` §7.

## Stack rules

- Go (module `sephira`), official MCP SDK `github.com/modelcontextprotocol/go-sdk`.
- SQLite via `modernc.org/sqlite` (pure Go, FTS5). *No CGO: build with
  `CGO_ENABLED=0`.*
- No network listener in v0.1. stdio transport only.
- Never store secrets. Capture redacts by pattern; fixtures are anonymised and small.
- Never commit a real conversation, a database file or anything under `data/`.

## Layout (target for v0.1)

```
cmd/sephira/            entry point: `sephira mcp`, `sephira capture`, `sephira audit`
internal/store/        SQLite: episodes, facts, proposals, audit; migrations
internal/capture/      one package per source: claudecode/, hermes/, ...
internal/mcp/          tool definitions and handlers
internal/retrieval/    FTS5 query building, ranking, budget
```

## Commands

```
make check     # gofmt check, go vet, go test — the definition of green
make build     # CGO_ENABLED=0 static binary at bin/sephira
```

## Definition of done for a task

1. `make check` passes.
2. A test exists for the new behaviour, including the empty-result path.
3. `docs/protocol.md` is unchanged, or the change has an ADR.
4. Commit messages follow the conventional prefixes (`feat:`, `fix:`, `docs:`,
   `test:`, `chore:`), one logical change per commit.
5. The PR description says what changed, what was checked, and anything left open.

## Never

- Add a dependency without saying why in the PR.
- Return an error where the protocol says return an empty result.
- Log, print or commit the contents of episodes or tokens.
