# Workflow

1. **Understand.** Read the code the change touches end to end and the
   README design decisions about it. For a bug, find the root cause and grep
   every caller of the function you'll change: fix it once where they meet.
2. **Ask, don't assume.** If a choice changes behaviour the user sees, or
   the request conflicts with a design decision or invariant, ask first.
   Push back on changes that seem wrong.
3. **Pick the skill** from `AGENTS.md` if one matches, and follow it.
4. **Change only what's needed.** No drive-by refactors; propose them.
5. **Verify** (skill `ship-change`): `go build ./...`, `make test`,
   `make lint`; for UI changes also look at `make demo` or the
   `TestKeysAndViews` screen output.
6. **Document in the same change.** User-visible behaviour → README (keys,
   config, flags, troubleshooting). A choice someone could reasonably undo →
   a bullet in README **Design decisions** saying why.
7. **Commit only when asked.** The maintainer commits on `main`; anyone
   else works on a branch of their fork and opens a pull request
   (CONTRIBUTING.md). Never push unless asked.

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
