# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.5.1] - 2026-12-20

### Fixed

- Gemini adapter dropped assistant messages whose `type` was a model name (e.g.
  `qwen`) used by Gemini CLI forks. Any non-empty type other than
  info/error/warning/system/tool is now treated as an assistant turn. Verified on a
  real fork chat file: 49 messages, 48 assistant turns captured (was 1/49).

## [0.5.0] - 2026-12-20

### Added

- `sephira doctor` command: per-source path, existence and session file count.
- `opencode.Detect` helper used by doctor.

### Changed

- `sephira capture -source all` no longer aborts on the first failing source: it prints
  `source: error: ...` for that source, captures the rest, and exits non-zero at the end.

## [0.4.0] - 2026-12-20

### Changed

- Renamed the project to Sephira: repository `Allan-Ngugi-Nganga/sephira`, Go module
  `github.com/Allan-Ngugi-Nganga/sephira`, CLI binary `sephira`, environment variables
  with the `SEPHIRA_` prefix, default database `~/.local/share/sephira/sephira.db`, MCP
  server name `sephira`. No functional changes.

## [0.3.0] - 2026-12-20

### Added

- `sephira search` CLI subcommand with `-limit`, `-json` and an audit row per search.
- README notes for prebuilt Releases binaries and the macOS quarantine step.

## [0.2.0] - 2026-12-16

### Added

- SQLite store with FTS5 search and migrations.
- MCP tool `search_memory`.
- MCP tool `get_context`.
- MCP tool `remember` for fact proposals.
- MCP tool `get_episode`.
- Audit table with a SHA-256 hash chain over every read and proposal.
- `sephira capture` CLI.
- Capture adapters: Hermes, Claude Code, Codex, Gemini CLI, Cline, Roo Code,
  Cursor, Windsurf, OpenCode.
- `sephira review` CLI to accept or reject pending proposals.

## [0.1.0] - 2026-11-11

### Added

- Design documents: problem, design, protocol, capture matrix and roadmap.
- Protocol contract for tools, scopes, errors and token model.

[0.2.0]: https://github.com/Allan-Ngugi-Nganga/sephira/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/Allan-Ngugi-Nganga/sephira/releases/tag/v0.1.0
