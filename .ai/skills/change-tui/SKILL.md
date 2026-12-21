---
name: change-tui
description: Change docket's terminal UI (Bubble Tea v2) - keys, tabs, Day/Week/Month views, detail popup, filters, settings form, footer, help, status bar, colours or wording. Use for any change under internal/ui or to what the user sees on screen.
---

# Change the TUI

## 1. Read first

- `internal/ui/model.go`: `Model` fields, `uiMode`, the `…Msg` types,
  `Update`, `onKey`, `job`, `refresh`.
- The file for the area: `layout.go` (render, header, `helpView`,
  `statusBar`, `footer`, `hint`), `tabs.go` (tabs, `listLine`, `cell`),
  `day.go` / `week.go` / `month.go`, `detail.go`, `filters.go`
  (`tabPresets`), `settings.go`, `styles.go` (`palette`), `keys.go`.
- `docs/keys.md` and the **Screens** section of `docs/design.md` (Layout,
  Filters, Tabs, Colours).

## 2. Failing test first

- Extend the closest test in `internal/ui/model_test.go`
  (`TestKeysAndViews` for keys, `TestPresets`, `TestDetailsPopup`,
  `TestSettingsForm`, …): build with `store.Open(":memory:")` + `syncDemo`,
  send `tea.KeyPressMsg`, assert on `ansi.Strip(m.View().Content)`.
- Messages returned as `tea.Cmd` aren't run by `send`; call the cmd and
  feed its message back when the test needs the result.

## 3. Change it: rules

- **No blocking work in `Update` or `View`.** Network, keyring,
  `exec.LookPath`, store writes that may wait: wrap in `m.job(func(ctx)
  tea.Msg {…})` and handle the result message in `Update`.
- **Keys belong to one `uiMode`.** Add a mode only for a new screen that
  takes all keys; check `onKey`, `render` and `logoImage` agree.
- A new key: add it to `keys.go`, handle it in `onKey`, list it in
  `helpView` (and in `footer` if it is common there), and in the
  table of `docs/keys.md` (and `README.md` if it is a main key). Don't reuse a key already bound in the same mode.
- Colours only from `palette` (theme-able); never paint the terminal
  background. Red only for the active view and today (`accent`) and for
  failures and overdue (`error`). A new themeable colour also needs `config.Theme`, `newPalette`,
  the Themes block of `docs/configuration.md` and `TestPaletteTheme`.
- Widths: use `fit`, `spread`, `ansi`-aware helpers; check 60×15 (minimum)
  and ≥110 columns (detail panel appears).
- Wording: plain, no internal names, leave empty fields out
  (see guidelines/conventions.md).
- Filters are fixed presets per tab in `tabPresets`; match on shared
  constants (e.g. `sources.StatusDraft`), not on literal text.

## 4. Look at it

`make demo` (needs a real terminal: ask the user to run it if you can't)
and check both a light and dark background if colours changed. Then
`ship-change`.
