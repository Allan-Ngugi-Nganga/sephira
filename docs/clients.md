# Connect a client

Sephira is an MCP server: any client that can launch a local stdio server can use it.
Below is the configuration for every client the README lists. Three steps are the same
everywhere:

1. Have the binary: `make build` (→ `bin/sephira`) or a release download.
2. Capture some history into one database: `sephira capture -source all -db ~/sephira.db`.
3. Point the client at that database with `SEPHIRA_DB` in the server's `env`.

Use an **absolute** path to the binary everywhere (clients do not expand `~`). The same
`command` / `args` / `env` block works for every client; only the file and the key change.

```json
{
  "command": "/Users/you/sephira-bin/sephira",
  "args": ["mcp"],
  "env": { "SEPHIRA_DB": "/Users/you/sephira.db" }
}
```

Optional server-side knobs (all read from the same `env`): `SEPHIRA_SCOPES` (comma or space
separated scopes for stdio; unset grants all five read scopes plus `propose`), and the
hybrid-search trio `SEPHIRA_EMBED_URL`, `SEPHIRA_EMBED_MODEL`, `SEPHIRA_EMBED_API_KEY`.

**How verified:** only Claude Desktop was exercised against a real database by the
maintainer (see the README demo). Every other entry is composed from the client's own
documentation and has not been run here — if one does not work, open an issue with the
client, version and config.

## Claude Code

```sh
claude mcp add sephira -e SEPHIRA_DB=/Users/you/sephira.db -- /Users/you/sephira-bin/sephira mcp
```

Or in a project's `.mcp.json` (or `~/.claude.json`): `"mcpServers": { "sephira": { ...the block above... } }`.
Check with `claude mcp list`.

## Claude Desktop

Settings → Desktop app → Extensions → Local MCP servers → **Edit config**, which opens
`~/Library/Application Support/Claude/claude_desktop_config.json` (Windows:
`%APPDATA%\Claude\claude_desktop_config.json`, Linux: `~/.config/Claude/claude_desktop_config.json`):

```json
{
  "mcpServers": {
    "sephira": {
      "command": "/Users/you/sephira-bin/sephira",
      "args": ["mcp"],
      "env": { "SEPHIRA_DB": "/Users/you/sephira.db" }
    }
  }
}
```

Quit the app fully (⌘Q) and reopen, then turn the server on in the chat's tools menu.

## Cursor

`~/.cursor/mcp.json` (all projects) or `.cursor/mcp.json` in a project:

```json
{
  "mcpServers": {
    "sephira": {
      "command": "/Users/you/sephira-bin/sephira",
      "args": ["mcp"],
      "env": { "SEPHIRA_DB": "/Users/you/sephira.db" }
    }
  }
}
```

## Zed

`settings.json` — Zed calls MCP servers "context servers":

```json
{
  "context_servers": {
    "sephira": {
      "command": "/Users/you/sephira-bin/sephira",
      "args": ["mcp"],
      "env": { "SEPHIRA_DB": "/Users/you/sephira.db" }
    }
  }
}
```

## Codex CLI

`~/.codex/config.toml`:

```toml
[mcp_servers.sephira]
command = "/Users/you/sephira-bin/sephira"
args = ["mcp"]

[mcp_servers.sephira.env]
SEPHIRA_DB = "/Users/you/sephira.db"
```

`codex mcp list` (or `/mcp` in a session) should show it.

## Gemini CLI

`~/.gemini/settings.json`:

```json
{
  "mcpServers": {
    "sephira": {
      "command": "/Users/you/sephira-bin/sephira",
      "args": ["mcp"],
      "env": { "SEPHIRA_DB": "/Users/you/sephira.db" }
    }
  }
}
```

## Windsurf

`~/.codeium/windsurf/mcp_config.json`:

```json
{
  "mcpServers": {
    "sephira": {
      "command": "/Users/you/sephira-bin/sephira",
      "args": ["mcp"],
      "env": { "SEPHIRA_DB": "/Users/you/sephira.db" }
    }
  }
}
```

## Cline and Roo Code

Both are VS Code extensions with the same MCP settings shape: open the extension's MCP
Servers panel → **Edit JSON** (Cline: `cline_mcp_settings.json`; Roo Code: its own
`mcp_settings.json`) and add the `mcpServers` entry:

```json
{
  "mcpServers": {
    "sephira": {
      "command": "/Users/you/sephira-bin/sephira",
      "args": ["mcp"],
      "env": { "SEPHIRA_DB": "/Users/you/sephira.db" }
    }
  }
}
```

## OpenCode

`opencode.json` (project or global). Current OpenCode docs nest servers under
`mcp.servers`; `opencode mcp add` writes the same entry for you, so prefer it if the
schema has drifted:

```json
{
  "mcp": {
    "servers": {
      "sephira": {
        "type": "local",
        "command": ["/Users/you/sephira-bin/sephira", "mcp"],
        "environment": { "SEPHIRA_DB": "/Users/you/sephira.db" }
      }
    }
  }
}
```

## Hermes

Hermes takes an MCP server entry in its config with the same `command` / `args` / `env`
fields (stdio transport). Point `SEPHIRA_DB` at the database you captured.

## Hosted provider (HTTP, any MCP client that supports remote servers)

Instead of the local binary, a client that supports OAuth-protected HTTP MCP servers can
use `https://sephira.ngugi.work/mcp`. The server advertises its protected-resource
metadata (`/.well-known/oauth-protected-resource`) and runs the OAuth 2.1 flow with a
consent screen. A bearer token from that flow also works in `Authorization: Bearer …`.
See `docs/protocol.md` §5 for the endpoints.

## Troubleshooting

- `sephira doctor` — where each capture source looks, whether the path exists, how many
  files it has (`-json` for scripts).
- `sephira capture -source all -dry-run` — counts episodes per source without writing.
- Search the CLI to confirm the store has rows: `sephira search -db ~/sephira.db "<word>"`.
- Empty tool results in the client: confirm the client's server config points at the
  same `SEPHIRA_DB` the capture wrote to (two databases is the most common mistake), and
  that `SEPHIRA_SCOPES` (if set) includes the scope you are asking for.
