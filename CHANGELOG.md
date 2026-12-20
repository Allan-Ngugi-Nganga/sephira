# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.3.0] - 2026-12-20

### Added

- `tether search` CLI subcommand with `-limit`, `-json` and an audit row per search.
- README notes for prebuilt Releases binaries and the macOS quarantine step.

## [0.2.0] - 2026-12-16

### Added

- SQLite store with FTS5 search and migrations.
- MCP tool `search_memory`.
- MCP tool `get_context`.
- MCP tool `remember` for fact proposals.
- MCP tool `get_episode`.
- Audit table with a SHA-256 hash chain over every read and proposal.
- `tether capture` CLI.
- Capture adapters: Hermes, Claude Code, Codex, Gemini CLI, Cline, Roo Code,
  Cursor, Windsurf, OpenCode.
- `tether review` CLI to accept or reject pending proposals.

## [0.1.0] - 2026-11-11

### Added

- Design documents: problem, design, protocol, capture matrix and roadmap.
- Protocol contract for tools, scopes, errors and token model.

[0.2.0]: https://github.com/Allan-Ngugi-Nganga/tether/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/Allan-Ngugi-Nganga/tether/releases/tag/v0.1.0
