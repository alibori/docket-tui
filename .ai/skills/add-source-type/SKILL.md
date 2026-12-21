---
name: add-source-type
description: Add a built-in source type to docket (e.g. Linear, GitLab, Google Calendar) - a Source implementation, its registry entry, a fake-server test and docs. Use when asked to support a new backend natively. Not for one-off integrations, which a `command` source covers.
---

# Add a source type

## 0. Does it need to exist?

A `command` source (any program printing a JSON array, see
`docs/command-sources.md`) already covers most backends without touching docket. Build a type
only if it needs something a command can't give: secrets in the keyring and
a settings form, `Details` on `enter`, or actions. If unsure, ask the user.

## 1. Read first

- `internal/sources/source.go`: `Source`, `Instance`, `Details`, `Detailer`.
- `internal/sources/registry.go`: `Field`, `Type`, `Types`, `jiraType`,
  `githubType`, `issueFields`.
- The closest existing type: `jira.go` (REST + paging + lazy setup +
  `jira_details.go`) or `github.go` (client lib, concurrency limit).
- `internal/model/item.go`: kinds, stages, priority meaning.

## 2. Failing tests first: `internal/sources/<name>_test.go`

- `httptest.Server` serving `testdata/<name>/<path with / → _>.json`
  (copy `fakeGitHub`). Use real, trimmed API responses; fake names only
  (`acme`, `PROJ-1`), never real data.
- One `Test<Name>Fetch` checking id, kind, status, priority, due per item;
  one for errors (401, bad JSON). A case in `registry_test.go` for `New`'s
  validation.

## 3. Implement `internal/sources/<name>.go`

- A struct with what `New` builds, and
  `Fetch(ctx, since) ([]model.Item, error)` returning the **full current
  set**; ignore `since` (each sync replaces the source's items).
- Item `ID` = the backend's own stable id (refresh adds the prefix). Title
  starts with the human key (`PROJ-123 …`, `owner/repo#42 …`) so `/` finds it.
- Set `Kind` (decides the tab), `Status` in plain words, `Stage`
  (`todo/doing/done`, so "Hide finished" works), `Priority` 0–5 per the
  scales in `docs/design.md`, `Due` if any, `URL` only if `http(s)`.
- Honour `ctx` on every request. Bound pages and concurrency; log
  (`slog`) when results are cut, as GitHub does past 100.
- Errors a user will see in the footer: short, say what to fix.
- Optional: implement `Detailer` for `enter`. Lazy one-time setup shared by
  `Fetch` and `Details` must be safe under `-race` (see `Jira.setup`).

## 4. Register it in `registry.go`

- A `var <name>Type = Type{Name, Label, About, Fields, New}`; append to
  `Types` in the order the form should offer it.
- `Fields`: `Secret` for tokens (with `Env` override if there is a
  well-known variable), `Required`, `Default`, `Placeholder`, and `Help`
  written for the user. Issue sources append `issueFields...`.
- `New` validates everything that goes into a URL, query or prompt
  (`https://` prefix, regexp for names) and returns a helpful error.
- `OnDemand: true` only if a run is slow or costs money.
- Nothing in `config` or `ui` should need changing. If it seems to, stop and
  ask: the registry is meant to be the only place.

## 5. Document and ship

- The source tables in `README.md` and `docs/sources.md`; a section in
  `docs/sources.md` on what it shows and how to get a token; a
  `[sources.<name>]` example in `docs/configuration.md`; and bullets in
  `docs/design.md` for API choices (endpoint, paging limits, priority map).
- Demo: only if the type brings a new kind or feature the demo can't show.
- Then follow `ship-change`.
