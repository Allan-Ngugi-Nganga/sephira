# Contributing

Sephira is an early project, and small contributions are useful. Bug reports, documentation fixes, anonymised fixtures, adapter checks and focused pull requests are all welcome. You do not need to understand the whole design to send your first PR.

## Your first PR

1. Pick an issue labelled `good first issue` or `help wanted`.
2. Fork the repository, then clone your fork:
   ```sh
   git clone https://github.com/<your-user>/sephira.git
   cd sephira
   ```
3. Build and check it locally. This needs Go 1.27 or newer, as declared in `go.mod`:
   ```sh
   make build
   make check
   ```
   `make check` runs `gofmt`, `go vet` and `go test ./...`. `make lint` runs `golangci-lint` when it is installed.
4. Create a branch, commit your change and open a PR. In the PR description, say what changed and paste the commands you ran.

If an issue is unclear, ask in the issue before starting. A small, correct PR is better than a large one that is hard to review.

## Non-code contributions

Documentation fixes, typo corrections, example scripts, anonymised test fixtures and clear bug reports are welcome. They are reviewed the same way as code. If you find a broken setup step, open an issue or a PR with the command you tried.

## Contribute with your AI agent

You can ask Claude Code, Cursor, Codex or any coding agent to work on an issue. Point it at `AGENTS.md`, `docs/capture-matrix.md` and the issue itself. Those files carry the build commands, the invariants and the adapter contract. Review what the agent produces before opening the PR, and run `make check` yourself.

## Ground rules

- Read [`docs/problem.md`](docs/problem.md) and [`docs/design.md`](docs/design.md) before changing behaviour. If a change contradicts an invariant, say so in the issue.
- Never commit real conversation data. Fixtures must be anonymised and small.
- Never commit secrets. `.gitignore` covers the obvious cases; tests check redaction.
- One logical change per pull request.

## Commit messages

Conventional prefixes, imperative subject, under 72 characters, body explains why.

```
feat: sqlite episode store with migrations
fix: adapter skipped messages longer than 64kb
docs: capture matrix for twelve coding agents
test: claude-code adapter fixtures
chore: ci workflow for build, vet, test
```

## Branch and PR flow

- Branch from `main`: `feat/…`, `fix/…`, `docs/…`, `test/…`.
- Open a PR. CI must be green before merge.
- The PR description states what changed and what was checked.

## Adapters

A new capture adapter needs: `detect`, `discover`, `read`, `checkpoint`; a fixture
directory with at least one anonymised sample; a parse test; and a row in
[`docs/capture-matrix.md`](docs/capture-matrix.md).

## Decisions

Design decisions are recorded in [`docs/design.md`](docs/design.md) section 7.
A new ADR goes there with context, alternatives and the chosen option.

## Licence

By contributing you agree your work is licensed under Apache-2.0.
