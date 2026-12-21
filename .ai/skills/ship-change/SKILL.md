---
name: ship-change
description: Finish a docket change - build, race tests, lint, docs (README and docs/), and a Conventional Commit when the user asks to commit. Use at the end of every code change in docket, before saying it's done.
---

# Ship a change

## 1. Verify

```sh
gofmt -l .           # must print nothing
go build ./...
make test            # go test -race ./...
make lint            # golangci-lint v2
```

- All must pass. If a tool is missing (e.g. `golangci-lint`), say so; don't
  claim it passed.
- A failing test you didn't touch: report it with its output, don't
  "fix" it by weakening the assertion.
- The tests written before the code (guidelines/workflow.md) now pass. If a
  behaviour change still has none, add one and check that it fails without
  the change.
- UI change: run `go run ./cmd/docket --print --demo` for data, and ask the
  user to check `make demo` when the look matters.

## 2. Review your own diff

`git diff` and check:

- Only what was asked changed; no stray debug, no commented-out code.
- Invariants in guidelines/architecture.md hold (IDs, replace-on-sync,
  nothing blocking in `Update`, logs not on stdout).
- Outside text cleaned; secrets not logged or written to the config file.
- New exported names have a comment.

## 3. Document

- Anything a user sees differently: the file in `docs/` that the table in
  `AGENTS.md` gives for it, and `README.md` if it is mentioned there. Keep
  the README short: details go in `docs/`.
- `docs/design.md`: one bullet, in its section, with the *why* for any choice a
  later change might undo.
- `.ai/` itself: if you changed an invariant, a package's role, or a
  workflow a skill describes, update that file in the same commit.

## 4. Hand off

As simple as the change allows: what changed, test results, anything not
checked or left for the user. Then ask: **OK**, **OK & commit**, or
**other** (what to change). Always ask it with your interactive question
tool (`AskUserQuestion` in Claude Code, where "Other" is added for you),
never as plain text, unless you have no such tool.

## 5. Commit (only when asked)

- The maintainer commits on `main`; contributors on a branch for a pull
  request (see guidelines/workflow.md). Never push unless asked.
- Conventional Commits: `type(scope): subject` (imperative, lower case,
  ≤ 72 chars); body explains what was wrong/missing and why, wrapped at 72.
  Match the style of `git log`.
- Stage specific files, not `git add -A`; never commit `config.toml`,
  `*.db`, `.env*` or `bin/`.
