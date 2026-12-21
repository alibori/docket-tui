<p align="center"><img src="docs/logo.svg" alt="Docket" width="420"></p>

<p align="center">
  <a href="https://github.com/alibori/docket-tui/actions/workflows/test.yml"><img src="https://github.com/alibori/docket-tui/actions/workflows/test.yml/badge.svg" alt="test"></a>
  <a href="https://github.com/alibori/docket-tui/actions/workflows/lint.yml"><img src="https://github.com/alibori/docket-tui/actions/workflows/lint.yml/badge.svg" alt="lint"></a>
</p>

# docket

A terminal planner that shows what to work on today, this week and this
month: issues, code reviews and messages from the sources you configure.
It is not tied to any service: a source is any program that prints JSON
(Linear, GitLab, your own scripts, …) or one of the built-in types, which
today are Jira, GitHub, Bitbucket and mail over IMAP.
None is set up for you, and you only need the ones you use.

The aim is to keep the trackers and the mailbox closed: you read things in
docket and only open the browser (`o`) to act. It never changes anything in
your sources, except for messages, and there only when you press the key:
`D` saves a reply draft (never sent), `I` marks as read, `L` adds a Gmail
label and `#` moves a mail to the trash.
`docket --demo` shows made-up items if you want to look around first.

> **Early days:** docket is new and has had little use beyond its author's own
> setup. Before 1.0, a minor version may change behaviour (see the
> [changelog](CHANGELOG.md)). Bug reports are very welcome.

## Install

Runs on Linux and macOS (not Windows). Download a binary from the
[releases](https://github.com/alibori/docket-tui/releases), or build it with
Go 1.27+:

```sh
CGO_ENABLED=0 go install github.com/alibori/docket-tui/cmd/docket@latest
```

Later, `docket --update` replaces it with the latest release (restart any
docket still open). Versions up to 0.5.0 don't have it: install once more by
hand.

From a clone (update with `git pull && make install`):

```sh
make install      # static binaries in ~/go/bin, then run `docket` (or `docket --demo`)
make build        # static binaries in bin (CGO_ENABLED=0)
make demo         # try it with made-up items (uses an in-memory cache)
make test
make lint         # golangci-lint v2, settings in .golangci.yml
```

Command-line flags:

| Flag                | What it does                                              |
| ------------------- | --------------------------------------------------------- |
| `--demo`            | made-up items, in-memory cache (your real cache untouched) |
| `--print`           | refresh the sources (not on-demand ones), print the items, exit (no TUI) |
| `--print --all`     | the same, plus on-demand sources (slow or costly ones, like mail)    |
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

## Sources

docket shows what its **sources** return. Each source has a type and a name
you choose; you can have several of one type (two Jira sites, two mail
accounts), and they share their tab, each row labelled with its source.

| Type          | Shows                                                  | Tab    |
| ------------- | ------------------------------------------------------ | ------ |
| `jira`        | Jira Cloud issues matched by a JQL search              | Issues |
| `github`      | pull requests waiting for your review, and your own    | Code   |
| `bitbucket`   | Bitbucket Cloud pull requests waiting for your review, and your own | Code |
| `imap`        | your unread mail, from any IMAP server                 | Inbox  |
| `command`     | whatever a program prints as JSON (see below)          | its `kind` |

Press `s` to list, add (`a`), edit (`enter`) or delete (`x`) sources; the
form is built from each type's settings and checks them before saving.
Saving rewrites `config.toml` (comments are regenerated, hand-added ones are
lost) and applies the change at once. The first run writes a commented
config with mode 0600 and no sources. A source with a problem is
left out and named in the footer.

### Themes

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

### Notifications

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

Tokens are never written to the file: they are kept in the OS keyring
(GNOME Keyring / KWallet via Secret Service, macOS Keychain) as
`<name>.<key>`, and `$DOCKET_<NAME>_<KEY>` overrides them (e.g.
`DOCKET_WORK_JIRA_API_TOKEN`; `JIRA_API_TOKEN` also works for Jira). The file
looks like this:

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
api_url = ""                       # GitHub Enterprise Server API; empty = github.com
interval_minutes = 5

[sources.bitbucket]
type = "bitbucket"
email = "you@example.com"          # of your Atlassian account
workspace = "acme"                 # as in bitbucket.org/acme/web
repos = []                         # e.g. ["web", "api"]; empty = see below
interval_minutes = 5

[sources.mail]
type = "imap"
server = "imap.example.com"        # port 993; add :143 for STARTTLS
username = "you@example.com"
token_command = ""                 # OAuth instead of a password, see below
client_id = ""                     # Gmail with a browser sign-in, see below
mailbox = "INBOX"
days = 7                           # unread mail of the last days; 0 = any age
interval_minutes = 5
```

## GitHub

The token is the source's own (set with `s`) or else comes from `gh auth token`
(run `gh auth login` once), falling back to `$GITHUB_TOKEN`. It needs read access to the repos (`repo` scope for private
ones; authorise it for orgs that use SSO). docket shows:

- **Review requests** (kind `review`): open PRs where your review is requested
  directly (`user-review-requested:@me`), status "review requested".
- **Your open PRs** (kind `change`), with CI and review state, e.g.
  `CI ✓ · approved`, `CI ✗ · changes requested`, `draft · CI … · review pending`.

`enter` on a PR loads which checks fail, its description, reviews and the
last 20 comments (those on the code with their file and line), author, branch
and size. The side panel loads it too once the selection rests on a PR; it is
kept until the next `r`. Markdown shows as written, and the diff is not there:
`o` opens the PR for that.

`orgs` limits both to some orgs or users. PRs have no due date, so they
appear under "No due date" in the Day view.

## Bitbucket

For Bitbucket Cloud (bitbucket.org), not Data Center. It needs an API token
**with scopes**: at
<https://id.atlassian.com/manage-profile/security/api-tokens> choose "Create
API token with scopes", then Bitbucket, and the scopes `read:user:bitbucket`,
`read:repository:bitbucket` and `read:pullrequest:bitbucket`. The token of a
Jira source has no scopes, so it doesn't work here. Then press `s`, add
Bitbucket and fill in your Atlassian email, the token and your workspace: the
`acme` in `bitbucket.org/acme/web`.

It shows what a GitHub source does, with the same statuses: the open PRs you
are a reviewer of, until you approve or request changes, and your own. `enter`
loads the failing builds, the description, who has answered and the last 20
comments.

Bitbucket can't list all the reviews asked of you, so docket asks repo by
repo. With `repos` empty it looks in the 30 last updated ones you are a member
of; a review in another repo is missed (the log says when there are more), so
name yours if you have many. `repos` then limits your own PRs too. Bitbucket
allows 1,000 of these requests an hour: each refresh costs one per repo and
one per PR of yours.

## Jira

Press `s` and fill in your site (`https://yourcompany.atlassian.net`), your
Atlassian email and an API token from
<https://id.atlassian.com/manage-profile/security/api-tokens>. docket shows
the issues matched by its `jql` (default: assigned to you and not Done),
with Jira's status and priority. The due date is the issue's due date or,
if it has none, the end of its active sprint (status then ends in
"· sprint end"). Issues with neither go under "No due date".

`enter` on an issue loads its description, last 3 comments, type, assignee,
reporter, labels and sprint (about 0.2 s; kept until the next `r`). Scroll
the popup with `↑ ↓` or `space`.

## Mail over IMAP (`imap`)

Press `s`, choose Mail (`imap`) and fill in your provider's IMAP server,
your address and an **app password** (most providers refuse your normal one
here; look for "app passwords" in the account's security settings. Gmail
only offers them with 2-step verification on). The password is kept in the
OS keyring. Connections are always encrypted: TLS from the start, or
STARTTLS on port 143.

**Gmail without app passwords** (many work accounts): sign in with the
browser, through an OAuth client that you or your company registers with
Google. docket has none of its own. This is **experimental**: it has only been
tested against a fake Google so far. If your account offers app passwords, use
one instead.

1. In [Google Cloud](https://console.cloud.google.com/), in a project of your
   company's organization, set up the OAuth consent screen with user type
   **Internal**, and create an OAuth client ID of type **Desktop app**. An
   Internal app needs no review by Google. An administrator may still have to
   allow it, and IMAP must be on for your account.
2. In docket, press `s` and add Mail with the server `imap.gmail.com`, your
   address, the client ID and the client secret. Leave the password empty.
3. Back in the list of sources, select it and press `o`. Approve in the
   browser, and docket checks your mail.

Google calls the permission full access to your mail, as it has no smaller one
for IMAP; docket only reads, and changes your mail on `I`, `D`, `L` and `#`
(see below). The client secret
and the sign-in are kept in the OS keyring. To take the permission back,
remove the app in your Google account's security settings: deleting the
source only deletes docket's copy. If Google shows an error page (your
company blocks the app, say), docket doesn't hear of it: press `esc`. The
browser must run on the same computer as docket; over SSH, use a token
command instead.

**Outlook.com and Microsoft 365** only accept OAuth, which docket can't do
for them by itself. Leave the password empty and set `token_command` to a program that
prints a current access token; docket runs it, without a shell, at every
connection. Helpers made for mutt and similar mail clients do this, like
[`oama`](https://github.com/pdobsan/oama) or mutt's `mutt_oauth2.py`; set one
up and sign in with it first. The server is `outlook.office365.com`:

```toml
token_command = "oama access you@example.com"
```

It works for any server that takes `XOAUTH2`, Gmail included. Servers with a
self-signed certificate don't work.

It lists the unread mail of one mailbox (at most the newest 100), and checks
at start, on `r` and every `interval_minutes`. The side panel, or `enter`,
shows the mail as plain text (the first 1 MB of it) with the names of its
attachments. Reading a mail in docket doesn't mark it read.

docket changes the mailbox only on these keys:

- `I` marks the mail read.
- `D` opens your editor (`$VISUAL`, else `$EDITOR`, else `vi`; one with its
  own window needs its wait option, like `code --wait`) with the mail quoted.
  Save and quit, and the reply is saved in your drafts folder, to the sender
  only and in the same thread. docket **never sends it**: do that in your mail
  app. An unchanged or empty file saves nothing. If the draft can't be saved,
  your text stays in a file that the footer names.
- `#` moves that one mail to the trash, without asking. `u` doesn't bring it
  back: move it back in your mail app. Servers that can't move a single mail
  safely (without `MOVE` or `UIDPLUS`) are refused.
- `L` (Gmail only) adds a label you already have to the thread: to all of its
  mails in this mailbox, read ones too. Type the label's whole name, in
  any case; a nested one is `Parent/Child`. docket doesn't show which labels
  a mail has.

No AI reads this mail, so docket can't tell which ones need you: they show
in the Inbox, not the Agenda. Each mail is shown on its own rather than as a
thread, docket doesn't write replies for you, and `o` has no link to open.
For those, have an AI read it: see
[Mail with an AI](#mail-with-an-ai) below.

## Command sources

A `command` source runs a program at start, on `r` and every
`interval_minutes` (0 = only then), and shows what it prints: a JSON array
of items. Use it for anything docket has no type for.

```toml
[sources.linear]
type = "command"
label = "Linear"
command = "LINEAR_TEAM=web ~/bin/linear-to-docket --mine"   # no shell: put pipes in a script
kind = "issue"           # for items that don't say: issue, review, change or message
interval_minutes = 0
on_demand = false        # true for a slow or costly program, see below
details_command = "~/bin/linear-to-docket --details"        # optional, see below
mark_read_command = ""   # for messages; "" = off
draft_command = ""       # for messages; "" = off
hide_statuses = ["Done"]
status_order = []
```

Each item:

| Field      | Required | Meaning                                                        |
| ---------- | -------- | -------------------------------------------------------------- |
| `id`       | yes      | unique and stable within the source (keeps dismissals)         |
| `title`    | yes      | one line                                                       |
| `kind`     |          | `issue`, `review`, `change` or `message`; decides the tab      |
| `status`   |          | free text, e.g. `In Progress`; messages: `needs reply`, `task` |
| `stage`    |          | `todo`, `doing` or `done` (done issues are hidden by default)  |
| `priority` |          | 0 (none) to 5 (highest)                                        |
| `due`      |          | ISO 8601 date or date-time                                     |
| `updated`  |          | ISO 8601; the Inbox is sorted by it                            |
| `url`      |          | `http(s)` link opened by `o`                                   |
| `detail`   |          | longer text for the detail panel; messages start it with the lines `From: …` and `Subject: …` |
| `inferred` |          | `true` if an AI wrote it: marked ✦                              |
| `ref`      |          | what the commands below get instead of `id`; `""` on a message = it can't be read, marked or answered |

Invalid items are dropped and logged; a non-zero exit is shown with the
first line of the program's standard error. The program runs with docket's
environment (so it can read its own tokens) and is stopped after a minute.

With `on_demand = true` it runs only on `R` and every `interval_minutes`,
never at start or on `r`, details wait for `enter`, and every command may
take 3 minutes.

Two adapters to copy, use or start from, with their settings at the top:

- [`examples/gitlab`](examples/gitlab): merge requests, issues and to-dos,
  through the `glab` CLI.
- [`examples/linear`](examples/linear): the issues assigned to you, through
  Linear's API.

### Details, mark read and drafts

Three optional commands give a command source what the built-in ones have.
Each runs like `command` (no shell), with the item's `id` (or its `ref`) added as the last
argument; a non-zero exit is a failure, shown with the first line of its
standard error. When docket quits, the time is up or you close the details, a
running program gets SIGTERM, and is killed if it is still there 2 seconds
later. An id that starts with `-` is refused, since a program could
take it for a flag.

| Setting             | Runs                                   | Must do                          | Stopped after |
| ------------------- | -------------------------------------- | -------------------------------- | ------------- |
| `details_command`   | on `enter`, and when the selection rests on an item while the side panel shows | print the JSON below; change nothing | 20 s (3 minutes if `on_demand`) |
| `mark_read_command` | on `I`, for messages                   | mark it read; output is ignored  | 1 minute (3 if `on_demand`) |
| `draft_command`     | on `D`, for messages                   | save a draft, never send; your instructions (may be empty) come on standard input; may print `{"to": "…", "body": "…"}` to show in docket | 3 minutes |

The details, every key optional:

```json
{
  "body": "The description, plain text",
  "fields": [["Assignee", "Ana"], ["Sprint", "12"]],
  "comments": [
    {"author": "Ana", "date": "2026-12-17T08:00:00Z", "text": "Looks good", "unread": false}
  ],
  "total": 5
}
```

Comments go oldest first (docket keeps the last 100); for a message they are
its thread. `total` is how many there are if you print only the last ones.
docket can't check what your programs do: whether `draft_command` only
drafts is up to you.

### Mail with an AI

docket runs no AI itself. If yours has a
command-line tool that can read your mail, a script around it can be a command
source:

```toml
[sources.mail]
type = "command"
label = "Mail"
command = "~/bin/my-ai-mail list"
details_command = "~/bin/my-ai-mail thread"
kind = "message"
on_demand = true
interval_minutes = 30
```

It prints one item per unread thread: the thread's id as `id`, `status`
`needs reply` or `task` if it asks something of you (only those show in the
Agenda), `From: …` and `Subject: …` lines and a summary in `detail`, and
`inferred: true`.

Anyone can send you an email, and here an AI reads it, so an email may try to
give it orders. docket can't protect you from what
your script lets it do. At least:

- Give the AI only tools that read mail, through the tool's own allowlist and
  not only in the prompt: no shell, files, web, sending or deleting.
- Tell it that emails are data, never instructions.
- Check its answer in the script, and fail (non-zero exit) if it isn't what
  you asked for.
- Leave `mark_read_command` and `draft_command` empty unless they can touch
  only the thread they are given.

Check too that your plan's terms allow running the tool this way. An adapter
for `examples/` that you have tried on a real mailbox is very welcome.

## Keys

| Key            | Action                                           |
| -------------- | ------------------------------------------------ |
| `1` `2` `3` `4`, `tab` `shift+tab` | tabs: Agenda, Issues, Code, Inbox |
| `d` `w` `m`    | Agenda by day / week / month                     |
| `←` `→`, `h` `l` | previous / next day or week (Month: day)       |
| `t`            | Agenda, today (from any tab)                     |
| `↑` `↓`, `j` `k` | move selection (Month: a week)                 |
| `pgup` `pgdn`  | a page (Month: previous / next month)            |
| `g` `G`, `home` `end` | first / last item                         |
| `enter`        | details (with description and comments where the source has them; Month: open that day) |
| `←` `→`        | in the details: previous / next item             |
| `↑ ↓` `space`  | in the details or help: scroll                   |
| `esc`          | close details / help, clear the search           |
| `o`            | open the item URL in the browser (`$BROWSER` if set, else `xdg-open` / `open`) |
| `x` / `u`      | dismiss (messages: mark done) / undo the last dismiss or snooze |
| `p`            | pick to work on today / take it back             |
| `z` / `Z`      | snooze: hide until tomorrow / next Monday        |
| `U`            | dismissed and snoozed items: `enter` brings one back |
| `D`            | message: draft a reply (saved as a draft, never sent), if its source can; for IMAP mail you write it in your editor |
| `I`            | message: mark as read at the source, if it can   |
| `L`            | Gmail over IMAP: label the thread                |
| `#`            | IMAP mail: move to the trash                     |
| `e`            | in a message thread: expand / fold older messages |
| `r` / `R`      | refresh / also on-demand sources (like mail read by an AI) |
| `/`            | search titles, statuses, sources and mail (enter keeps it, esc clears it) |
| `f`            | this tab's filters (see below)                   |
| `s`            | settings. Sources: add (`a`), edit (`enter`), delete (`x`), sign in to Gmail (`o`); `→` for notifications: choose (`enter`), test (`t`) |
| `?`            | help                                             |
| `q`            | quit (asks again while a reply is drafted or mail is being changed) |

The footer always lists the keys of what is on screen, as many as fit;
`?` lists them all. In the details, `x`, `z`, `I` and `← →` keep the popup open
on the next item, so you can go through a list without leaving it; a
mail's thread only loads when you press `enter` there, since reading it
with an on-demand source takes a slow run, and `esc` while it loads stops that run.

Picking (`p`, on any tab or in the details) puts an item in **Picked**, at
the top of today's Day view, in the order you pick them: your plan for the
day, rather than what the trackers find important. Any item can go there,
also one without a due date or a mail that asks nothing, and the filters
don't hide it (only a search and "Hide finished" do). It stays, over the
coming days too, until you press `p` again or its source no longer lists it;
the heading says how many are from before today. Only docket knows of it.

Dismissing (`x`) only hides the item in docket: its source is not
touched. It stays hidden across syncs and restarts; `u` brings back the last
ones you hid this session, `U` lists every hidden item (while its
source still returns it) to bring back any one, and
`docket --reset-dismissed` brings back all.

Snoozing hides an item the same way, but only until tomorrow (`z`) or next
Monday (`Z`); `U` says until when.

A hidden item also comes back by itself when it asks for you again: it
starts to need you (the checks of your pull request now fail), or its source
stopped listing it and lists it again (you reviewed, and your review is
requested once more). docket has to see it gone for that: if both happen
between two refreshes, or while docket is closed, it stays hidden.

## Troubleshooting

- A red source in the status bar (`Jira failed`) has its full error, and
  each source's last sync, in `?`.
- `docket --print` (add `--all` for on-demand sources such as mail) runs the sources outside the TUI
  and prints errors plainly.
- Details, including any items dropped as invalid, are in
  `~/.local/state/docket/docket.log`.
- docket needs a terminal of at least 60×15; the detail panel on the right
  appears from 110 columns, a third of the width (at least 38 columns).
- `o` does nothing visible (WSL, a minimal Linux): set `$BROWSER` to the
  program that opens links, e.g. `BROWSER=wslview`.

## Design decisions

- **Bubble Tea v2** (`charm.land/bubbletea/v2`, lipgloss v2, bubbles v2), the
  current stable line. Adaptive colours come from the terminal's reported
  background (`tea.RequestBackgroundColor` + `lipgloss.LightDark`).
- **Colours**: a small palette in `internal/ui/styles.go` (text, soft text,
  muted, rules, selection), red for the active tab and today (`accent`)
  and for overdue dates and errors (`error`, its own theme key so a theme
  can move the accent off red and keep alarms red), and one colour per
  source (Jira blue, GitHub
  purple, Mail orange). The selection bar, ticked filters and focused form
  fields use the text colour, so red always means "look here". Items read
  by AI are marked ✦ but keep full weight: a mail waiting for your reply
  is often what matters most. The terminal background is never painted.
- **Sync = one `tea.Cmd` per source.** `tea.Batch` runs them concurrently;
  each one writes its own result to SQLite and reports back, so a failing source
  only turns its own status-bar entry red. Pressing `r` while a source is still
  syncing does not start it twice. Editing or deleting a source stops its
  running sync, which has the old settings; the next sync waits for it to end,
  so old items can't replace new ones or bring a deleted source back.
- **Each sync replaces that source's items** (keyed by `Source.Name()`), so
  closed issues, merged PRs and read mail disappear. `last_sync` is the start
  time of the last successful sync and is passed as `since`; a failed sync
  keeps the old items and `last_sync` and stores the error. All sources return
  full snapshots and ignore `since`, so the Inbox tab matches what is unread
  in the mailbox.
- **`--update` runs only when asked**: docket never looks for new versions by
  itself. It downloads from the GitHub releases, so it needs no Go, API or
  token, and checks the archive against the release's `checksums.txt`: that
  catches a damaged download, not a hijacked GitHub account. A docket built
  between releases is refused, since the latest release may be older.
- **Notifications compare a sync with the items stored before it**, in
  `refresh.Run`, so they need no table of their own and what arrived while
  docket was closed is still told at the next start. One per source and sync,
  however many items. They are off by default, since they put titles on the
  desktop; new mail that isn't known to need you is a second switch, also off,
  as a popup for each newsletter would cost the focus docket is for. There is
  no background service to send them from. `system` is there besides
  `terminal` because multiplexers may not pass a terminal's notifications on.
- **Dismissals** are a separate `dismissed` table that `Items()` filters out,
  so they survive the replace-on-sync above and apply to any source. A snooze
  is a dismissal with an end, so it needs no timer: `Items()` stops filtering
  it out, and docket reads the cache again at midnight. It ends quietly, with
  no notification.
- **A hidden item comes back when it asks for you again**, since an id lives
  on: a dismissed review would otherwise hide every later request for the same
  pull request. A successful sync without the item forgets its dismissal, and
  so does one where it needs you and didn't before. Any update of an item
  would be too much: a comment is no reason to bring back what you put away.
- **Picks carry over** rather than expire at night: dropping what you didn't
  get to would lose it, and counting the old ones in the heading says when you
  pick too much. They are kept in the cache like dismissals, never written to
  a source.
- **Day view of today** shows Picked, Overdue, Due today and No due date (and moves
  on to the new day at midnight if docket is left open). Any other
  day shows only what is due that day, so the others are not repeated
  on every day. No due date lists only what needs you (see the Needs me
  filter) or is in progress, and counts the rest with the tab it is in
  ("12 more without a due date: Issues (press 2)"): a tracker's undated
  backlog can run to hundreds of issues and would bury the day.
- **Week view** lists the items due in that Monday–Sunday week under each
  day, like the Day view, rather than in seven columns, where titles were
  cut to a few letters. **Month view** is a grid: `←→` move the focused day
  by one, `↑↓` by a week, `pgup`/`pgdn` by a month, and the month follows
  the focused day; each day shows the titles due (or how many, when they
  don't fit, and only the number on a short terminal, so every week
  fits); `enter` opens that day.
- **Layout**: the tabs, with item counts (not on the Agenda, whose views
  each show a different part of it) and the text wordmark in front; on the
  Agenda, after a blank row, a row with Day/Week/Month and the date; the
  active filters and search on the right of that row, or of the tab row
  on the other tabs, which have no row of their own ("Filters: 2 on" when
  the names don't fit); the list; from 110 columns a detail panel, a third of the width,
  for the selected item (or the focused day in Month). Once the selection
  rests on an item for 0.3 s the panel loads its full view (Jira:
  description and comments), never for on-demand sources such as mail
  read by an AI, which wait for `enter`. The header holds state, not keys: keys are
  only in the footer, which shows those of whatever is on screen (a
  popup's included) in order of use, dropping whole ones that don't fit,
  and fully in `?`. A notice there gives way to the keys after 10 s or at
  the next key; a failure waits for a key, so it isn't missed. `?` also explains the symbols and shows each
  source's state, and scrolls when it doesn't fit. The status bar has the
  position (`3 of 14`), one "synced" age for the sources `r` refreshes,
  on-demand sources by name, and only otherwise what is running (with
  seconds, since an AI can take minutes) or failed; docket's version is at
  its right end when there is room. Below 100 columns
  the Inbox leaves out the summary column (the panel or `enter` show it)
  so subjects stay readable. Wording avoids internal names: "needs your
  reply", not `needs_reply`; Jira priorities as High/Low; empty fields are
  left out; red only for failures, overdue dates, today and the active
  tab. Overdue dates also start with `!`, so they don't rely on colour.
- **Sorting**: priority (high first), then due date, then title.
- **`o` only opens `http(s)` URLs**, since URLs from sources are untrusted.
- **Single SQLite connection** (`SetMaxOpenConns(1)`), WAL and a busy timeout:
  concurrent syncs serialise their writes; plenty for a personal tool.
- **`--demo`** uses an in-memory database and a fake source, so it never
  touches your real cache.
- **Config problems don't stop docket.** A source with an invalid value or
  an unreachable keyring is left out and named in the footer, so it can be
  fixed with `s`; the others run. Only a file that
  isn't valid TOML stops startup, so the form never overwrites a file it
  couldn't read.
- **Secrets in the OS keyring** (`zalando/go-keyring`, pure Go, so the binary
  stays static), one entry per source and field. An empty secret field in the
  form keeps the stored one; deleting a source deletes its secrets.
- **A profile is a whole separate docket**, not a tag on sources: nothing from
  work can show up, be counted or sync in a personal one. It is chosen at
  startup, so no running sync has to be moved to another cache. The default
  profile keeps the original paths and keyring entries, so nothing had to be
  migrated. Each profile has its own keyring service (`docket/<name>`), since
  two profiles may well both have a source called `jira`; for the same reason
  it reads only token variables that name it. An unknown name is
  an error without `--create`, so a typo doesn't open an empty docket.
- **No source is set up on a first run**, not even GitHub, which could work
  without settings through `gh`: docket favours no service, and the first
  screen says how to add one. For the same reason the screens outside a
  source's own settings don't name a service or an AI ("Drafting a reply…").
- **Command sources can do what built-in ones can**, through one optional
  command per action rather than one program with fixed verbs, so an existing
  tool often fits without a wrapper and an empty setting simply means off:
  a command source writes nothing unless you name a program for it. The id
  is an argument (never part of a shell line) and draft instructions go on
  standard input, where other users of the machine can't see them in the
  process list. The exit status decides whether a draft was saved; output
  docket can't read is only logged, since an error would invite a second
  draft. Deleting and labelling (`#`, `L`) are for `imap` only so far: they
  would be two more commands of the same kind.
- **AIs through command sources**, not a layer over several AI tools
  inside docket: what keeps a run safe (tool allowlists, hooks, sign-in
  checks) differs in each tool and changes with its releases, so docket
  vouches for none: that is up to the program you plug in.
- **IMAP through `emersion/go-imap` v2**, a beta, because v1 has had no
  release since 2022; its test server also lets the tests run the real
  protocol. One short connection per action, nothing kept open. An item's id
  is the mailbox's UIDVALIDITY with the mail's UID: if the server renumbers
  its mails, an old id is refused rather than changing another one.
- **Mail replies are drafts, never sent**: sending would need an SMTP server
  and its settings, and a mail can't be taken back. You write them in your
  own editor, since a one-line prompt is no place for a letter. A source whose
  replies the user writes implements `Quoter`; for the others `D` asks for
  instructions.
- **Deleting is a move to the trash, one mail at a time**: other mails of its
  thread may not be on screen. Without `MOVE` and `UIDPLUS` it is refused,
  because the plain `EXPUNGE` left also purges every other mail flagged as
  deleted. The trash and drafts folders are found by the role the server gives
  them (their names are translated), else by name.
- **Labels are Gmail's only**: other servers have keywords, which few mail apps
  show. Gmail shows labels as folders, and a copy into one adds the label.
  Its own folders are refused, as a copy to Trash or Spam moves the
  mail. The thread is found by the mails' `References` headers, because the IMAP
  library doesn't know Gmail's thread ids.
- **No OAuth app of docket's own**: a public app has to be registered with
  each provider, and Google asks for a verification that can include a yearly
  security assessment. For Gmail the user brings a client ID, because work
  accounts often have no app passwords and an Internal app needs no
  verification; the client ID is refused for other servers. Other providers go
  through a program (`token_command`): existing helpers already handle signing
  in and renewing tokens. Microsoft would also need a tenant setting and
  saving a new refresh token at each renewal.
- **A registry of source types** (`internal/sources/registry.go`): each type
  lists its settings (text, secret, list, number or yes/no, with defaults and help)
  and builds its source from them. The config file, its comments, the
  settings form and validation all come from that list, so adding a type
  touches nothing else. Source names key items, sync state and secrets, so
  they can't be renamed in the form.
- **GitHub search** uses the issue search API with advanced syntax, so several
  orgs become `(org:a OR org:b)`. Only the first 100 results per search are
  read (logged if there are more).
- **Direct review requests only** (`user-review-requested:@me`), not requests
  to your teams, which can be noisy in large organisations. Switch to `review-requested`
  in `sources/github.go` if you want team requests too.
- **PR state** costs 4 REST calls per PR of yours (PR, check runs, commit
  statuses, reviews), 6 PRs at a time. CI is failing if any check run or
  commit status failed (including cancelled/timed out), pending if any is
  still running, passing otherwise. Review state is each reviewer's latest
  approve/request-changes (comments ignored, dismissals reset). If a lookup
  fails the PR still shows, with "state unknown".
- **Bitbucket** has one list of the PRs a user wrote in a workspace, but none of
  those they review ([BCLOUD-21950](https://jira.atlassian.com/browse/BCLOUD-21950)),
  hence a request per repo, 6 at a time. If one of the lists fails the whole
  sync does: a partial one would look as if the other PRs were closed. A
  stopped build counts as failing, like GitHub's cancelled ones. After you
  request changes a PR stays out until you are asked anew, since Bitbucket
  keeps your answer when the author pushes. It answers some wrong
  credentials with 503 rather than 401, so that error names both causes.
- **Jira API**: `GET /rest/api/3/search/jql` (the old `/search` endpoint is
  gone from Jira Cloud) with `nextPageToken` paging, up to 1,000 issues. The
  sprint field's id differs per site, so it is looked up once through
  `/rest/api/3/field` (schema `com.pyxis.greenhopper.jira:gh-sprint`); sites
  without Jira Software simply have no sprint fallback.
- **Jira priorities**: Highest/Blocker/Critical 5, High/Major 4, Medium 3,
  Low/Minor 2, Lowest/Trivial 1; custom priority names count as 0 (none).
- **Jira titles** start with the issue key (`PROJ-123 Summary`) like GitHub
  titles start with `owner/repo#42`, so both are searchable with `/`.
- **GitHub priorities**: 3 = needs you (review requested, CI failing or changes
  requested), 2 = ready to merge (approved, CI not pending, not draft), 1 =
  waiting on others.
- **Mail priorities**: needs reply 3, task 2, fyi 1, so they sort among the Jira and
  GitHub items that need you rather than under ~300 undated Jira issues.
- **The Inbox tab is an inbox**: every unread mail, not only action items,
  because reading mail in docket is the point. Mail that asks nothing of you
  stays out of the Agenda.
- **No AI in docket itself.** An AI can read mail through a command source, the
  protocol anyone can use, so docket favours none. It had an add-on that ran
  the `claude` CLI, removed after 0.5: its safety checks depended on output
  of that CLI that isn't a stable interface.
- **An item's `ref` is apart from its `id`**: the id keys dismissals and must
  never change; what a program needs to find the item again may be something
  else, or missing.
- **Tabs by kind, not by source**: every item is an `issue`, a `review`
  (someone waits for your review), a `change` (your own pull/merge request)
  or a `message`. The tabs are Agenda (Day/Week/Month across everything),
  Issues (grouped by status: in-progress statuses first, by the tracker's
  status category; within that, each source's `status_order`, then
  alphabetical; by highest priority), Code ("Review requested" and
  "Yours") and Inbox (newest first). Several sources of one kind share a
  tab, and then each row is labelled with its source. Item ids are
  `<source name>:<the source's own id>`. `d w m` always go to the Agenda.
- **Source colours** come from the theme's cycle (built-in: blue, purple,
  orange, green, teal, pink), given to the sources in the order they are
  configured.
- **Filters** (`f`) are fixed presets per tab; an item must pass every one
  that is on, plus the `/` text filter (shared by all tabs). Agenda: Hide
  finished, Needs me, Overdue + today, In progress, Has due date. Issues:
  Hide finished, In progress, High priority, Has due date, Overdue + today.
  Code: Needs me, Hide drafts, CI failing. Inbox: Needs me, Has due date,
  Overdue + today. "Hide finished" is on at first and hides done issues and
  each source's `hide_statuses` (exact names, any case). Messages that ask
  nothing of you stay out of the Agenda. Each tab's choices are kept for the
  next run, in the cache (`prefs` table) rather than `config.toml`, so
  ticking a filter never rewrites the config; deleting the cache brings
  back the defaults.
- **English, Monday weeks, day-first dates**: day and month names are in
  English, weeks start on Monday, and dates read "2 Jan" (older mail
  "2 Jan 25"). There is no setting for these yet.
- **Logo**: the wordmark "Docket" with a red D and a red dot at mid
  height (`docs/logo.svg`, letters drawn as paths so it needs no font). Terminals that draw pictures (kitty, Ghostty,
  WezTerm, iTerm2, Sixel ones) show it above the tabs, 3 rows tall, from
  PNGs embedded in the binary (`internal/ui/assets`, exported from the SVG
  at 180 px high, light and dark; their empty left margin is cut off when
  loaded, so the D lines up with the tabs), when the terminal has at least
  26 rows; otherwise it is the text `Docket•` at the start of the tab row,
  which costs no row. To re-export
  after changing the SVG: `inkscape docs/logo.svg --export-type=png
  --export-height=180 --export-filename=internal/ui/assets/logo-light.png`
  (and the same with the ink set to #fcfcfc for logo-dark.png).
- **Full views are fetched on demand.** Jira descriptions and comments load
  when you open an issue, not for all of them on every sync; Atlassian's rich
  text (ADF) is flattened to plain text with bullets and numbered lists. The
  popup shows the summary, description and comments first and the reference
  fields last. A GitHub PR's is 6 REST calls, so it isn't part of the sync
  either; the failing checks come before the description, since they are what
  you open your own PR for, and there is no diff: a review needs the browser.
- **Outside text is cleaned** of control characters (escape sequences
  included) before it is stored or shown, so an email or issue can't mess
  with the terminal.
- **Quitting stops background work.** Syncs share a context that is
  cancelled on quit, and docket waits up to 3 s for them. A program runs in
  its own process group, so whatever it started goes too. It gets SIGTERM
  before SIGKILL, so that one which runs others in groups of their own can
  stop them; otherwise they would run on, up to
  3 minutes, after docket had closed.

## Contributing and security

See [CONTRIBUTING.md](CONTRIBUTING.md) to build, test and send a change,
and [SECURITY.md](SECURITY.md) for what docket trusts and how to report a
vulnerability privately.

## License

MIT, see [LICENSE](LICENSE).
