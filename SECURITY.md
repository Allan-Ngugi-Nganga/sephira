# Security Policy

## Reporting a vulnerability

Report security issues privately by email to **allan@ngugi.work**.

Do not open a public GitHub issue, discussion or pull request for a suspected
vulnerability, and do not include exploit details in public channels. If you are
unsure whether something is a security issue, report it privately first.

Please include:

- the affected version or commit;
- a description of the issue and its impact;
- steps to reproduce, or a minimal proof of concept;
- any suggested mitigation.

## Scope

In scope:

- the SQLite store, including migrations, FTS5 queries and the audit hash chain;
- the token model: scopes, token handling, revocation and the stdio trust
  boundary (the OS user is the identity);
- capture paths: how adapters read agent session files, path handling,
  redaction of secrets, and checkpointing;
- the MCP server: tool inputs, scope enforcement and responses.

Out of scope:

- vulnerabilities in third-party dependencies or coding agents themselves
  (report those upstream);
- attacks that require an already-compromised local account;
- issues that only affect a deliberately modified build.

## What to expect

- We aim to acknowledge a report within 3 working days.
- We aim to provide an initial assessment within 7 working days.
- We will keep you updated on progress and tell you when a fix is released.
- We will credit reporters in the release notes unless you ask us not to.

Please give us a reasonable window to fix the issue before any public
disclosure.
