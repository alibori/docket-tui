# Conventions

## Code

- Simplest thing that works. Stdlib first (`cmp.Or`, `slices`, `errors.Is`,
  `strings.Cut`), then an existing dependency. Adding a dependency needs a
  reason the user agrees with; it must be pure Go (static binary).
- No interface with one implementation, no config for a fixed value, no
  scaffolding "for later". Optional capabilities are small interfaces a
  source may implement (`Detailer`, `Drafter`, `MailActor`), checked with
  `sources.DetailerOf` and the like.
- Reuse before writing: `model.Clean`, `sources.SplitCommand`,
  `Settings.Str/List/Int`, `fit`, `spread`, `listLine`, `m.job`.
- Comments say **why**, in plain sentences; every exported name and every
  non-obvious unexported one has one. Package comment on one file per
  package.
- Errors: wrap with `%w` and context (`fmt.Errorf("open cache %s: %w", …)`).
  Errors a user sees say what to do: "the site URL must start with
  https://", "write a whole number, like 10".
- Deliberate shortcuts with a known ceiling get a `ponytail:` comment naming
  the ceiling and the upgrade path.
- `errcheck` exclusions live in `.golangci.yml`; add one there only for a
  call whose error is truly irrelevant, with the reason in the comment.

## Wording (UI, errors, README)

- Plain words, no internal names: "needs your reply", not `needs_reply`;
  "High", not `4`. Empty fields are left out.
- Mail wording is provider-neutral ("mail", not "Gmail") except where the
  Gmail connector really is meant.
- Red only for the active view and today (`accent`) and for failures and
  overdue dates (`error`).

## Tests

- Stdlib `testing` only: no testify, no mocks library. Table tests where
  cases repeat.
- HTTP sources: `httptest.Server` serving `testdata/<source>/<path with / →
  _>.json` (see `fakeGitHub`, Jira tests). Add a fixture rather than inline
  JSON when it is a real API response.
- Store: `store.Open(":memory:")`.
- UI: drive `ui.New(...)` with `tea.KeyPressMsg` on demo data
  (`syncDemo`, `sources.DemoInstances()`), assert on
  `ansi.Strip(m.View().Content)`. `TestKeysAndViews` covers every key.
- Claude add-on: tests use a fake `claude` script; never call the real CLI.
- Concurrency-sensitive code gets a test that fails under `-race`
  (`make test` runs with `-race`).
- One focused test per behaviour change; no per-function suites.
