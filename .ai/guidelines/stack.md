# Stack

Versions are in `go.mod`; check it before relying on an API. Bump a
dependency only when asked or needed for the change.

| Area            | What                                         | Used for / notes |
| --------------- | -------------------------------------------- | ---------------- |
| Language        | Go 1.27 (`go 1.27.5`)                         | Modern stdlib welcome: `cmp.Or`, `slices`, `maps`, `min`/`max`, range-over-int. |
| Build           | `CGO_ENABLED=0`, `-trimpath -ldflags "-s -w"` | One static binary. **Every dependency must be pure Go.** |
| TUI             | Bubble Tea v2 `charm.land/bubbletea/v2`       | Elm-style `Model`/`Update`/`View`; `tea.Cmd` for all background work. v2 API: `tea.KeyPressMsg`, `View()` returns `tea.View`, `tea.RequestBackgroundColor`. Not v1 (`github.com/charmbracelet/bubbletea`): don't copy v1 examples. |
| Styling         | Lip Gloss v2 `charm.land/lipgloss/v2`         | Styles and layout; `lipgloss.LightDark` for adaptive colours. |
| Widgets         | Bubbles v2 `charm.land/bubbles/v2`            | Only `key` (bindings) and `textinput` (filter, form, reply). Write simple views by hand rather than pulling in more widgets. |
| ANSI            | `github.com/charmbracelet/x/ansi`             | Width-aware truncation; `ansi.Strip` in tests. |
| Storage         | SQLite via `modernc.org/sqlite` (pure Go)     | `database/sql`, driver name `sqlite`, WAL, one connection. No ORM, plain SQL. |
| Config          | TOML via `github.com/BurntSushi/toml`         | `config.toml`, `themes/*.toml`; written by hand-rolled `config.Save`. |
| Secrets         | `github.com/zalando/go-keyring`               | OS keyring (Secret Service, Keychain). |
| GitHub          | `github.com/google/go-github/v93`             | REST client; `golang.org/x/sync/errgroup` limits concurrent PR lookups. |
| Jira            | stdlib `net/http` + `encoding/json`           | Jira Cloud REST v3 (`/rest/api/3/search/jql`), no client library. |
| Bitbucket       | stdlib `net/http` + `encoding/json`           | Bitbucket Cloud REST 2.0, no client library. |
| Calendar (ICS)  | `github.com/emersion/go-ical`                 | Parsing and repeating events (through `teambition/rrule-go`); fetched with stdlib `net/http`. |
| Mail (IMAP)     | `github.com/emersion/go-imap/v2` (beta), `go-message` | `imapclient` for the protocol, `go-message` for MIME and charsets; tests use its `imapmemserver`. |
| Mail (HTML)     | `golang.org/x/net/html`                       | Turns HTML mails into text (`htmlText` in `imap.go`). |
| Logging         | stdlib `log/slog`, text handler to a file     | `$XDG_STATE_HOME/docket/docket.log`. |
| Tests           | stdlib `testing`, `net/http/httptest`         | No assertion or mock libraries. Run with `-race`. |
| Lint            | golangci-lint v2 (`.golangci.yml`)            | Default linters; `errcheck` exclusions documented there. |
| Make            | `Makefile`                                    | `build`, `install`, `test`, `lint`, `run`, `demo`. |

Platforms: Linux and macOS (process groups in `internal/proc/group_unix.go`;
`group_other.go` is the fallback). Terminal images (logo) through Bubble Tea's
image support on kitty/Ghostty/WezTerm/iTerm2/Sixel terminals.

Not in the stack, on purpose: no web framework, no ORM, no CLI framework
(stdlib `flag`), no DI, no codegen, no CGO.
