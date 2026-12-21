# Architecture

One static binary (`CGO_ENABLED=0`) plus an optional add-on, module `github.com/alibori/docket-tui`,
Go 1.27. No server, no background service: work happens only while the TUI
is open.

## Data flow

```
config.toml + OS keyring ──► config.Instances ──► []sources.Instance
                                                        │ one tea.Cmd per source
                                                        ▼
                       refresh.Run: Fetch → model.CleanItem → prefix IDs
                                                        │
                                                        ▼
                         store (SQLite): Replace(source, items), RecordSync
                                                        │
                                                        ▼
                         ui.Model: load → tabs / day / week / month / detail
```

## Packages

| Path                | Owns                                                                 |
| ------------------- | -------------------------------------------------------------------- |
| `cmd/docket`        | flags, log file, config/theme load, store open, `--print`, quit wait |
| `cmd/docket-claude-mail` | the add-on's commands (`init`, `list`, `details`, `read`, `draft`), `--guard`, its settings file and log |
| `internal/claudemail` | the locked-down `claude` run, its settings and tool checks. Only the add-on imports it |
| `internal/proc`     | command lines and process groups, shared by both programs             |
| `internal/model`    | `Item`, kinds, stages, `Clean`/`CleanItem`, date helpers             |
| `internal/sources`  | `Source`, `Detailer`, `Drafter`, `MailActor`, `SignIner`; the type registry; Jira, GitHub, IMAP, command, demo |
| `internal/refresh`  | `Run`: fetch one source and store its snapshot                       |
| `internal/store`    | SQLite cache: items, `dismissed`, `sync`, `prefs`                     |
| `internal/config`   | `config.toml` load/save, secrets in keyring, themes, XDG dirs, profiles |
| `internal/ui`       | Bubble Tea v2 model: `model.go` (state, Update, keys), `layout.go` (header, help, footer, status bar), `tabs.go`, `day/week/month.go`, `detail.go`, `filters.go`, `settings.go`, `styles.go` |

## Invariants: do not break

- **docket knows no AI**: nothing in `cmd/docket` or the packages it imports
  depends on `internal/claudemail`; the add-on speaks the public command
  protocol only.
- **Item IDs** are `<source name>:<source's own id>`, set in `refresh.Run`,
  never by a source. Source names key items, sync state, dismissals and
  secrets, so they can't be renamed.
- **Each sync replaces that source's items** (full snapshot). Sources ignore
  `since`. A failed sync keeps the old items and records the error.
- **Kinds decide tabs**, not sources: `issue` → Issues, `review`/`change` →
  Code, `message` → Inbox; Agenda shows all.
- **The registry is the single list of source types**
  (`sources/registry.go`). Config file, its comments, settings form and
  validation all derive from `Type.Fields`. Adding a type touches nothing
  else in config or UI.
- **Nothing blocking in `Update`.** Network, keyring, `exec.LookPath`,
  programs: run them through `m.job(...)` (counted in `Jobs`, uses
  the app context cancelled on quit) and return a `…Msg`.
- **One screen owns keys at a time**: `uiMode`. The reply prompt
  (`replying`) is the only overlay outside it.
- **A profile is a whole separate docket**, chosen once at startup
  (`config.UseProfile`): config and cache paths go through
  `config.ProfileDir`, secrets through the profile's own keyring service.
  The default profile keeps the paths without `profiles/`.
- **Logs go to the file** (`slog`), never stdout: it would corrupt the TUI.
- **docket never writes to sources**, except messages' `D` (one draft) and
  `I` (mark one read), each only on its key. Command sources do so only
  through `draft_command` and `mark_read_command`, empty by default.
- **Ask for capabilities with `sources.DetailerOf`/`DrafterOf`/
  `MailActorOf`/`SignInerOf`**, not a type assertion: a command source has the
  methods but maybe not the programs.
- **Config problems don't stop docket**: a bad source is left out and named
  in the footer. Only invalid TOML stops startup.
- **Single SQLite connection** (`SetMaxOpenConns(1)`), WAL, busy timeout.
  Schema changes: the schema in `store.go` is version 0 (`PRAGMA
  user_version`); a change adds an upgrade step in `store.Open` that runs
  when `user_version` is lower, then bumps it.
