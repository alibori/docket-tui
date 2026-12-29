# Configuration

## Command-line flags

| Flag                | What it does                                              |
| ------------------- | --------------------------------------------------------- |
| `--demo`            | made-up items, in-memory cache (your real cache untouched) |
| `--print`           | refresh the sources (not on-demand ones), print the items, exit (no TUI) |
| `--print --all`     | the same, plus on-demand sources (slow or costly ones, like mail)    |
| `--standup`         | print the [standup](keys.md#standup), exit. Issues and pull requests come from the cache, so they are as of the last refresh |
| `--reset-dismissed` | show every item you hid with `x`, `z` or `Z` again        |
| `--profile <name>`  | open a separate docket, see [Profiles](#profiles)         |
| `--profile <name> --create` | make that profile and open it                     |
| `--version`         | print the version                                         |
| `--update`          | replace docket with the latest release, exit              |

## Files

| What   | Where                                                         |
| ------ | ------------------------------------------------------------- |
| Config | `$XDG_CONFIG_HOME/docket/config.toml` (default `~/.config`)   |
| Cache  | `$XDG_CACHE_HOME/docket/docket.db` (default `~/.cache`)       |
| Log    | `$XDG_STATE_HOME/docket/docket.log` (default `~/.local/state`); past 10 MB it moves to `docket.log.old` |

## Profiles

A profile is a separate docket, for example one for work and one for
personal things: its own sources, tokens, cache, hidden items and filters.

```sh
docket --profile work --create   # once, to make it
docket --profile work            # from then on
docket                           # the default profile
```

The other flags work on the profile you name, e.g.
`docket --profile work --print`. The status bar shows which profile is open.
To switch, quit and start docket with the other one, or keep both open in two
terminals; a shell alias saves typing (`alias dw='docket --profile work'`).

A profile keeps its config in `profiles/<name>/config.toml` and its cache in
`profiles/<name>/docket.db`, under the folders listed in [Files](#files).
Themes and the log are shared.

Token variables aren't: a profile reads only
`$DOCKET_<PROFILE>__<NAME>_<KEY>` (two underscores after the profile), e.g.
`DOCKET_WORK__JIRA_API_TOKEN` for the source `jira` in `work`, and ignores
`$DOCKET_<NAME>_<KEY>` and `$JIRA_API_TOKEN`, which are the default
profile's. A GitHub source without a token of its own still uses your `gh`
login or `$GITHUB_TOKEN` in any profile: give it a token to keep accounts
apart.

To remove a profile, first delete its sources with `s`, which removes their
tokens from the keyring, then delete its two `profiles/<name>` folders.

## Settings and `config.toml`

Press `s` to list, add (`a`), edit (`enter`) or delete (`x`) sources; the
form is built from each type's settings and checks them before saving.
Saving rewrites `config.toml` (comments are regenerated, hand-added ones are
lost) and applies the change at once. The first run writes a commented
config with mode 0600 and no sources. A source with a problem is
left out and named in the footer.

Tokens are never written to the file: they are kept in the OS keyring
(GNOME Keyring / KWallet via Secret Service, macOS Keychain) as
`<name>.<key>`, and `$DOCKET_<NAME>_<KEY>` overrides them (e.g.
`DOCKET_WORK_JIRA_API_TOKEN`; `JIRA_API_TOKEN` also works for Jira). Without
a keyring (a server, WSL), see [Troubleshooting](keys.md#troubleshooting). The
file looks like this:

```toml
[sources.jira]
type = "jira"
label = "Jira"                     # optional; shown next to its items
base_url = "https://yourcompany.atlassian.net"
email = "you@example.com"
jql = "assignee = currentUser() AND statusCategory != Done ORDER BY priority DESC"
hide_statuses = ["Done"]           # hidden by the "Hide finished" filter
status_order = []                  # Issues tab sections first, e.g. ["To Do", "Backlog"]
interval_minutes = 5               # minutes between refreshes; 0 = only at start and on r

[sources.github]
type = "github"
orgs = []                          # empty = all
team_reviews = false               # true = also reviews asked of your teams
api_url = ""                       # GitHub Enterprise Server API; empty = github.com
interval_minutes = 5

[sources.bitbucket]
type = "bitbucket"
email = "you@example.com"          # of your Atlassian account
workspace = "acme"                 # as in bitbucket.org/acme/web
repos = []                         # e.g. ["web", "api"]; empty = see sources.md
interval_minutes = 5

[sources.mail]
type = "imap"
server = "imap.example.com"        # port 993; add :143 for STARTTLS
username = "you@example.com"
token_command = ""                 # OAuth instead of a password, see sources.md
client_id = ""                     # Gmail with a browser sign-in, see sources.md
mailbox = "INBOX"
days = 7                           # unread mail of the last days; 0 = any age
interval_minutes = 5
```

## Themes

docket ships one theme, which follows your terminal's light or dark
background. To make your own, add `themes/<name>.toml` to
`~/.config/docket`, set `theme = "<name>"` in `config.toml` and restart docket
(the theme is read at startup: no rebuild or `make install` needed). A theme
lists only the colours it changes (`"#rrggbb"`, used in light and dark);
everything else keeps the built-in value. The built-in theme, as light /
dark, with every key a theme can set:

```toml
text     = "#18181b"  # / "#fcfcfc"  text
soft     = "#343434"  # / "#e4e4e7"  secondary text
muted    = "#5b5b5b"  # / "#b0b0b0"  hints, metadata
line     = "#e4e4e7"  # / "#343434"  rules and borders
selected = "#f3f3f3"  # / "#1f1f21"  selected row background
accent   = "#e93f40"  #              active view, today
error    = "#e93f40"  #              errors, overdue dates
# given to the sources in order, then again from the start
sources  = ["#4169e2", "#8b5bd6", "#e49024", "#1f8a4c", "#0e7c86", "#c2337a"]
# (dark green, teal, pink: "#3fbf74", "#2fb5c0", "#e86aa6")
```

A missing or broken theme is named in the footer and docket uses the
built-in one.

## Notifications

docket can tell you about items that newly need you
(review requests, messages to answer, your changes whose checks fail or that
got changes requested, High issues), with a desktop notification. Press `s`,
then `→` for the Notifications tab, and choose one with `enter`; `t` sends a
test with the selected one. In `config.toml` it is `notifications`, at the top,
above the sources:

| Value        | Shows them with                                                 |
| ------------ | --------------------------------------------------------------- |
| `"off"`      | nothing (the default)                                           |
| `"terminal"` | your terminal (kitty, Ghostty, WezTerm, foot, iTerm2, …), also over SSH; nothing happens in others, and a multiplexer may hold them back |
| `"system"`   | `notify-send` on Linux (package `libnotify`), `osascript` on macOS |

Other new mail stays quiet unless you turn on "New mail too" there
(`notify_new_mail = true`). docket can't tell which mail of an `imap` source
needs you, so without it such a source never notifies.

They come only while docket is open, when a source refreshes (see
`interval_minutes`) and docket isn't in front; a terminal that doesn't report
that gets them always. A source's first refresh and hidden items
never notify. Notifications show titles and mail subjects, perhaps on your
lock screen too.
