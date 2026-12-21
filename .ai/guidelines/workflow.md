# Workflow

Every change goes plan → OK → failing test → code → passing test → handoff.

1. **Plan.** Read the code the change touches end to end, the guidelines,
   the matching skill from `AGENTS.md`, the design decisions about it
   (`docs/design.md`) and the other `docs/` files that `AGENTS.md` lists for it. For a bug, find the root cause and grep every caller of the function
   you'll change: fix it once where they meet. Then show a short plan: what
   changes, which files, which tests, open questions. Push back on changes
   that seem wrong or conflict with a design decision or invariant.
   **Edit nothing until the user says OK.**
2. **Failing test.** Write the tests first and run them. They must fail
   because the behaviour is missing: if the code doesn't compile yet, add a
   stub so that the assertion is what fails. A new test that already passes
   means the test or the plan is wrong.
3. **Implement.** The least code that makes them pass. No drive-by
   refactors; propose them. Never weaken a test to get it to pass. If the
   plan turns out wrong, stop and ask again.
4. **Passing test.** Run the new tests, then follow skill `ship-change`:
   full tests, lint, diff review, and docs in the same change.
5. **Handoff.** As simple as the change allows: what changed, test results,
   anything not checked or left for the user. Then ask: **OK**,
   **OK & commit**, or **other** (what to change). Always ask it with your
   interactive question tool (`AskUserQuestion` in Claude Code, where "Other"
   is added for you), never as plain text, unless you have no such tool.

Exceptions: docs, formatting and pure refactors have no new behaviour, so
they skip step 2 (for a refactor the existing tests pass before and after).
Typo-size edits also skip the plan.

**Commit only when asked**; "OK & commit" is asking. The maintainer commits
on `main`; anyone else works on a branch of their fork and opens a pull
request (CONTRIBUTING.md). Never push unless asked.

## Commits

Conventional Commits, as in `git log`: `feat:`, `fix:`, `refactor:`,
`chore:`, `docs:`, optional scope (`fix(ui):`, `fix(jira):`). Subject in the
imperative, lower case, ≤ 72 chars. Body: what was wrong or missing and why
this fixes it, wrapped at 72, plain prose. One logical change per commit.

## Commands

```sh
make build   # bin/docket, static
make test    # go test -race ./...
make lint    # golangci-lint v2 (.golangci.yml)
make demo    # made-up items, in-memory cache
go run ./cmd/docket --print --demo   # no TUI: prints demo items
```
