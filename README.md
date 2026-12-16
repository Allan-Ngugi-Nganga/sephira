# tether

**Working name.** Memory that belongs to you, not to whichever AI app you are in.

> Status: design phase. No code yet. The groundwork lives in [`docs/`](docs/).

## The problem

Every AI tool starts by not knowing you. You re-explain yourself to each one, and
what it learns about you stays locked inside that vendor. Today a developer uses
Claude Code, Cursor, Codex, Gemini CLI and more — and none of them knows what the
others were told.

## What this is

A small local service that captures your AI conversations, derives a versioned
memory from them, and hands each agent exactly the slice it needs — with your
consent, an audit log, and a way to revoke it.

- *Capture*: adapters that read what coding agents already store on disk.
- *Memory*: raw episodes (immutable) plus derived facts (versioned, sourced).
- *Access*: MCP tools over OAuth, scopes per agent, tokens that expire and can be
  revoked.
- *Control*: every read logged; agents propose facts, you approve them.

## Principles

1. User-owned. Your context is yours, exportable and deletable.
2. Local-first. Capture and storage happen on your machine by default.
3. Scoped. An agent sees the smallest slice that answers its question.
4. Auditable. Every read is recorded.
5. Revocable. One tap, the agent goes blind.
6. Facts need sources. No fact exists without the episode it came from.

## Docs

- [`docs/problem.md`](docs/problem.md) — who this is for and why now
- [`docs/design.md`](docs/design.md) — data model, invariants, failure modes
- [`docs/protocol.md`](docs/protocol.md) — tools, scopes, tokens, errors
- [`docs/capture-matrix.md`](docs/capture-matrix.md) — how each agent stores its history
- [`docs/roadmap.md`](docs/roadmap.md) — what v0.1 is and is not
- [`CONTRIBUTING.md`](CONTRIBUTING.md) — how to help

## Licence

Apache-2.0. See [`LICENSE`](LICENSE).
