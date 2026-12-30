# Capture matrix

Two roles, kept separate:

- *Client* — any agent that speaks MCP connects to the server; no per-agent work
  beyond a config snippet. All of the agents below support MCP.
- *Capture source* — the agent whose stored history is imported. Each needs a small
  adapter because each stores chats differently.

Status legend: *verified* = path and format confirmed from docs or this machine;
*needs fixture* = path known, exact schema to be confirmed with a sample file
before the adapter is written.

| Agent | Where its history lives | Format | Priority | Status |
| --- | --- | --- | --- | --- |
| Claude Code | `~/.claude/projects/<project>/<session>.jsonl` | JSONL, one message per line, includes tool calls, cwd, session id | 1 | verified |
| Hermes | local data dir on the host (sessions + memory files) | JSON / markdown | 1 | verified on this machine |
| Codex CLI | `$CODEX_HOME/sessions/YYYY/MM/DD/rollout-*.jsonl` (default `~/.codex`) | JSONL | 1 | fixture verified (synthetic); CODEX_HOME and incremental cwd covered by tests |
| Cursor | `~/Library/Application Support/Cursor/User/globalStorage/state.vscdb` and `workspaceStorage/<hash>/state.vscdb` | SQLite; chat blobs as JSON in keys; schema shifts between versions | 1 | fixture verified (synthetic) - schema needs real-file check |
| Gemini CLI | `~/.gemini/tmp/<project_hash>/chats/` | JSON, project-scoped | 2 | verified on a real chat file (incl. fork model-named message types) |
| Cline | VS Code globalStorage `saoudrizwan.claude-dev/tasks/<taskId>/` | JSON (`api_conversation_history.json`, `ui_messages.json`) | 2 | fixture verified (synthetic) |
| Roo Code | VS Code globalStorage `rooveterinaryinc.roo-cline/tasks/<taskId>/` | same layout as Cline | 2 | fixture verified (synthetic) |
| OpenCode | `~/.local/share/opencode/opencode.db` (SQLite since v1.2; older JSON) | SQLite | 2 | fixture verified (synthetic) - schema needs real-file check |
| Windsurf | `workspaceStorage/<hash>/state.vscdb` | SQLite, like Cursor | 3 | fixture verified (synthetic) - schema needs real-file check |
| Antigravity | `~/.gemini/antigravity/` (desktop app 2.x), `antigravity-ide/`, `antigravity-cli/` (agy) | SQLite `conversation_summaries.db` (workspace, title) + JSONL `brain/<id>/.system_generated/logs/transcript_full.jsonl` (steps: USER_INPUT, PLANNER_RESPONSE, ...) | 2 | verified on real files (macOS, IDE 2.8.0: 28 transcripts → 1,063 episodes) |
| Zed | `~/Library/Application Support/Zed/threads/` | LMDB binary | 3 | needs fixture |
| VS Code Copilot | partly workspace SQLite, partly GitHub servers | mixed | 3 | client only until proven |
| Amp | cloud-first, no verified local store | — | 3 | client only |

Platform roots: on macOS the VS Code dir is `~/Library/Application Support/Code/User/globalStorage/`;
on Linux `~/.config/Code/User/globalStorage/`; on Windows
`%APPDATA%\\Code\\User\\globalStorage\\`.

## Adapter contract

Each adapter implements:

- `detect()` — does the store exist, which version/path.
- `discover(since)` — conversations newer than the checkpoint.
- `read(conversation)` — normalise to the shared episode shape:
  `{source, conversation_id, project, role, text, ts, tool_name?, raw_ref}`.
- `checkpoint()` — store the cursor so re-runs import nothing twice.

Every adapter ships with small anonymised fixtures in the repo and a parse test.
When an agent changes format, only that adapter and its fixtures change.

## What to capture from each

- Human and assistant text: always.
- Tool calls: name and a short summary (command or file path), not full diffs by
  default; the user can opt into full. Secrets are redacted by pattern.
- Metadata: timestamp, project path, session id, cwd.
- Never: system prompts as facts, credentials, tokens.

## Capture cadence

A 30-second poll with checkpoints is enough for every local source and survives
restarts. Opening SQLite databases is read-only (immutable mode where possible).

## The universal fallback (not v0.1)

For agents whose history never touches the disk — cloud-only chats, web apps — the
only universal capture is at the operating-system layer: screen frames plus the
accessibility tree, like Screenpipe. Designed in, built only when a real user needs
an agent with no local files. It is heavier and more invasive than an adapter, so
it stays opt-in and off by default.

## Open questions

- Whether to keep tool calls in full or summarised (see above; proposal: summary
  by default).
- Cursor and Windsurf schema drift across versions — need at least two fixtures per
  version.
- Whether VS Code Copilot exposes enough locally to be worth an adapter.