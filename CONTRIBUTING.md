# Contributing

This is a design-phase project. The most useful thing right now is a sharp problem
report, a fixture file, or an argument about the design — code follows once the
groundwork is settled.

## Ground rules

- Read [`docs/problem.md`](docs/problem.md) and [`docs/design.md`](docs/design.md)
  first. If a change contradicts an invariant, say so in the issue.
- Never commit real conversation data. Fixtures must be anonymised and small.
- Never commit secrets. `.gitignore` covers the obvious cases; a test will check
  redaction once capture code exists.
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
