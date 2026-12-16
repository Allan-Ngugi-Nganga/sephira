# The problem

Every AI tool you use starts by not knowing you.

You have told one assistant your timezone, your stack, your current project, the
client who keeps changing the brief. Then you open a second assistant and you tell
it all of it again. Neither knows what the other was told. What each learns about
you stays inside that vendor and does not leave.

For a developer in 2026 this is not a mild annoyance. A normal working day touches
Claude Code, Cursor, Codex, Gemini CLI and an assistant in a chat window. Each one
holds a fragment of the same context: what you are building, what you decided
yesterday, which approach you rejected and why. The fragments never meet.

## Who has this problem

- *Developers using two or more coding agents.* They feel it most: they switch
  between editors and terminals all day and re-explain the same decision history
  every time.
- *AI-first solo builders and founders.* They use an assistant for product work, an
  agent for code, another for writing — and none shares memory.
- *Later, teams.* Shared organisational context (naming, conventions, past
  decisions) with per-person and per-agent permissions.

## What exists today

- *App-owned memory.* ChatGPT memory, Claude memory, Gemini saved info. Each works
  inside one vendor and does not export. The store belongs to the vendor.
- *Memory libraries for developers.* Mem0, Zep, Letta, Supermemory, Cognee, Honcho.
  An app calls them; the app owns the store; the end user has no scopes, no consent
  screen, no audit.
- *OpenMemory MCP (Mem0).* Closest existing thing: a local MCP memory server any
  MCP client can use. No per-app scopes, no consent record, no revocation per agent,
  and it only holds what someone explicitly added.
- *Capture tools.* Screenpipe, Rewind, Limitless, Microsoft Recall. They record
  ambient activity; they are not a scoped context service for agents.
- *Agent authorization.* Okta Cross App Access, Microsoft Entra Agent ID, Auth0
  Token Vault, MCP OAuth. They answer "may this agent call this tool"; none answers
  "what does this agent know about me".

No product combines: user-owned capture, a scoped consent handshake, an audit log,
revocable tokens, and access over MCP.

## Why now

- MCP is an open plug that every major coding agent already speaks. A personal
  layer can reach all of them without a vendor partnership.
- OAuth for MCP has settled enough to build a consent flow on.
- Local capture is finally easy: the agents people use already write their sessions
  to disk.

## Non-goals

- Not a chat app. Not a model. Not an agent.
- Not a scraper of other people's data, and not a tool for sharing context with
  third parties without the owner's approval.
- No secrets: API keys, passwords and tokens are never stored.
- Not an enterprise SSO product. Teams come later.

## What success looks like at v0.1

A developer with Claude Code and Hermes installed:

1. runs one command to import both histories into a local store;
2. connects the MCP server to a fresh Claude Code session;
3. asks "what am I working on?" and gets a correct answer from what was said in
   Hermes, with the source episode attached;
4. can see, in a log, that the read happened.
