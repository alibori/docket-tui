# Contributing

Thanks for helping. Bug reports, fixes and new source types are all
welcome; for anything big, open an issue first so we can agree on the
approach before you write it.

## Build and test

Needs Go 1.27+ and, for `make lint`, [golangci-lint](https://golangci-lint.run) v2.

```sh
make build   # bin/docket, a static binary
make test    # go test -race ./...
make lint    # golangci-lint, settings in .golangci.yml
make demo    # the TUI on made-up items, in-memory cache
go run ./cmd/docket --print --demo   # demo items without the TUI
```

Tests never touch real services: HTTP sources use `httptest` with fixtures
in `internal/sources/testdata`, the Claude add-on uses a fake `claude` script,
and the cache is `:memory:`. Keep it that way, and keep real names, emails
and ids out of fixtures.

## How the code is organised

[AGENTS.md](AGENTS.md) and [.ai/guidelines](.ai/guidelines) describe the
architecture, the invariants, the conventions and the security rules (they
are written for coding agents, and read just as well for people). The
README's **Design decisions** say why things are the way they are: read the
ones your change touches.

Some things that surprise people:

- Every dependency must be pure Go (the binary is static, `CGO_ENABLED=0`).
- Nothing blocking in Bubble Tea's `Update`: network, keyring and process
  work run as background jobs.
- A new source type is one registry entry (`internal/sources/registry.go`);
  for a one-off integration a `command` source is usually enough.
- Changes to the Claude mail add-on (`internal/claudemail`) are security-sensitive; each layer in
  [SECURITY.md](SECURITY.md) has a test that must keep failing without it.

## Sending a change

1. Fork, and make a branch from `main`.
2. One logical change per pull request, with a test that fails without it.
3. Update the README in the same change for anything a user sees
   (keys, config, flags), and add a **Design decisions** bullet for a choice
   someone might later undo.
4. `make test` and `make lint` pass; `gofmt -l .` prints nothing.
5. Commit messages follow [Conventional Commits](https://www.conventionalcommits.org)
   like `git log`: `fix(ui): keep the selection on today at midnight`.

Security problems: please don't open an issue, see [SECURITY.md](SECURITY.md).
