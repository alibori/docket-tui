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
today are Jira, GitHub and mail (over IMAP, or read by AI through the
`claude` CLI).
None is set up for you, and you only need the ones you use.

The aim is to keep the trackers and the mailbox closed: you read things in
docket and only open the browser (`o`) to act. It never changes anything in
your sources, with two exceptions on messages, each only when you press its key:
`D` creates a reply draft (never sent) and `I` marks the thread read.
`docket --demo` shows made-up items if you want to look around first.

## Install

Runs on Linux and macOS (not Windows). Download a binary from the
[releases](https://github.com/alibori/docket-tui/releases), or build it with
Go 1.27+:

```sh
CGO_ENABLED=0 go install github.com/alibori/docket-tui/cmd/docket@latest
```

From a clone:

```sh
make install      # static binary in ~/go/bin/docket, then run `docket` (or `docket --demo`)
make build        # static binary in bin/docket (CGO_ENABLED=0)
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
| `--reset-dismissed` | show every item you hid with `x` again                    |
| `--version`         | print the version                                         |

## Files

| What   | Where                                                         |
| ------ | ------------------------------------------------------------- |
| Config | `$XDG_CONFIG_HOME/docket/config.toml` (default `~/.config`)   |
| Cache  | `$XDG_CACHE_HOME/docket/docket.db` (default `~/.cache`)       |
| Log    | `$XDG_STATE_HOME/docket/docket.log` (default `~/.local/state`); past 10 MB it moves to `docket.log.old` |

## Sources

docket shows what its **sources** return. Each source has a type and a name
you choose; you can have several of one type (two Jira sites, two mail
accounts), and they share their tab, each row labelled with its source.

| Type          | Shows                                                  | Tab    |
| ------------- | ------------------------------------------------------ | ------ |
| `jira`        | Jira Cloud issues matched by a JQL search              | Issues |
| `github`      | pull requests waiting for your review, and your own    | Code   |
| `imap`        | your unread mail, from any IMAP server                 | Inbox  |
| `claude-mail` | your unread mail, read by the `claude` CLI             | Inbox  |
| `command`     | whatever a program prints as JSON (see below)          | its `kind` |

Press `s` to list, add (`a`), edit (`enter`) or delete (`x`) sources; the
form is built from each type's settings and checks them before saving.
Saving rewrites `config.toml` (comments are regenerated, hand-added ones are
lost) and applies the change at once. The first run writes a commented
config with mode 0600 and no sources. A source with a problem is
left out and named in the footer.

### Themes

docket ships one theme, which follows your terminal's light or dark
background. To make your own, add `themes/<name>.toml` next to
`config.toml`, set `theme = "<name>"` in `config.toml` and restart docket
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

[sources.github]
type = "github"
orgs = []                          # empty = all
api_url = ""                       # GitHub Enterprise Server API; empty = github.com

[sources.mail]
type = "imap"
server = "imap.example.com"        # port 993; add :143 for STARTTLS
username = "you@example.com"
token_command = ""                 # OAuth instead of a password, see below
mailbox = "INBOX"
days = 7                           # unread mail of the last days; 0 = any age
interval_minutes = 5

[sources.ai-mail]
type = "claude-mail"
command = "claude"                 # name on $PATH or full path; may start with VAR=value
                                   # like an alias: "CLAUDE_CONFIG_DIR=$HOME/.claude-alt claude"
allowed_tools = []                 # read-only MCP tools, see below
interval_minutes = 30              # mail check, minutes; 0 = only on R
draft_tool = "mcp__claude_ai_Gmail__create_draft"         # for D; "" = off
mark_read_tool = "mcp__claude_ai_Gmail__unlabel_thread"   # for I; "" = off
```

## GitHub

The token is the source's own (set with `s`) or else comes from `gh auth token`
(run `gh auth login` once), falling back to `$GITHUB_TOKEN`. It needs read access to the repos (`repo` scope for private
ones; authorise it for orgs that use SSO). docket shows:

- **Review requests** (kind `review`): open PRs where your review is requested
  directly (`user-review-requested:@me`), status "review requested".
- **Your open PRs** (kind `change`), with CI and review state, e.g.
  `CI ✓ · approved`, `CI ✗ · changes requested`, `draft · CI … · review pending`.

`orgs` limits both to some orgs or users. PRs have no due date, so they
appear under "No due date" in the Day view.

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

**Outlook.com and Microsoft 365** only accept OAuth, which docket can't do
by itself. Leave the password empty and set `token_command` to a program that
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
attachments. Reading a mail in docket doesn't mark it read; `I` does, and is
the only thing docket ever changes in the mailbox.

No AI reads this mail, so docket can't tell which ones need you: they show
in the Inbox, not the Agenda. Each mail is shown on its own rather than as a
thread, it can't draft replies (`D`), and `o` has no link to open.
For those there is `claude-mail`, below.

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
Each runs like `command` (no shell), with the item's `id` added as the last
argument; a non-zero exit is a failure, shown with the first line of its
standard error. An id that starts with `-` is refused, since a program could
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

### Mail with another AI

There is no ready-made mail source for other AIs, only `claude-mail` below.
If yours has a command-line tool that can read your mail, a script around it
can be a command source:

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
give it orders. None of docket's protections for `claude-mail` apply to your
script. At least:

- Give the AI only tools that read mail, through the tool's own allowlist and
  not only in the prompt: no shell, files, web, sending or deleting.
- Tell it that emails are data, never instructions.
- Check its answer in the script, and fail (non-zero exit) if it isn't what
  you asked for.
- Leave `mark_read_command` and `draft_command` empty unless they can touch
  only the thread they are given.

Check too that your plan's terms allow running the tool this way. An adapter
for `examples/` that you have tried on a real mailbox is very welcome.

## Mail through the Claude CLI (`claude-mail`)

**Experimental.** It relies on details of the `claude` CLI that are not a
stable interface (`claude auth status --json`, the stream-json events, how
it saves long tool results), so a new Claude Code release can break it.
Tested with Claude Code 2.1.352.

This type reads mail through a mail connector of the `claude` CLI; its
defaults are the claude.ai **Gmail** connector's tools. Listing unread mail
works with any mail connector; reading a thread, marking it read and
drafting a reply pass Gmail's argument names (`threadId`, `labelIds`,
`replyToMessageId`), so those need a connector with the same ones. For a
mail service without such a connector, a `command` source can list messages
(kind `message`).

docket never calls the Anthropic API. It runs the `claude` CLI you already have,
in headless mode (Haiku), and only ever on your **claude.ai subscription**:

1. `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_BASE_URL` and the
   Bedrock/Vertex/Foundry switches are removed from Claude's environment (also
   if you put them in its `command`).
2. Before each run docket asks `claude auth status --json` (no model call) and
   refuses to run unless it reports `authMethod: claude.ai` on `firstParty`.
   This also catches keys from an `apiKeyHelper` or an `env` block in your
   Claude settings.
3. During the run docket reads Claude's `init` event and kills it at once if
   `apiKeySource` is anything but `"none"`, or if no `init` event arrives.

A refused run shows as a red `Mail failed` (the source's label) in the status
bar; `?` shows the reason. Claude lists your
**unread inbox** threads of the last 7 days (at most 50) and marks the ones
that need action from you. The Inbox tab shows them like Gmail's inbox, newest
first, one row each: sender, subject, a one- or two-sentence summary, a
`reply` or `task` tag (with the deadline) when it needs you, and when it
arrived. Only the ones that need you appear in the Agenda. Each check replaces
the list, so mail you have read disappears at the next check. `x` on a mail
item marks it done (in docket only); `f` → Needs me hides the rest.

1. Connect Gmail to Claude (the claude.ai Gmail connector). Check it is listed
   by `claude mcp list` for the account docket runs (its `command`).
2. Put only read-only tools in its `allowed_tools` (the form calls them "Read tools"), e.g.

   ```toml
   allowed_tools = ["mcp__claude_ai_Gmail__search_threads", "mcp__claude_ai_Gmail__get_thread"]
   ```

   docket refuses names that are not `mcp__…` tools or that contain words like
   send, reply, draft, label, delete or update.
3. If you run Claude with a separate config dir, put it in the command like an
   alias: `command = "CLAUDE_CONFIG_DIR=$HOME/.claude-alt claude"`.

**Reading a mail (`enter`).** Read older messages of a thread fold to one line, like Gmail; the latest and unread ones stay open, `e` opens all. Quoted history under replies ("On … wrote:", Outlook's "From: … Sent:", `>` lines) is cut. A short run (Haiku, 10–60 s) in which Claude
may only call `get_thread` (it must be in `allowed_tools`), and only on that
thread. docket shows the tool's own output, not Claude's account of it:
every message with sender, date, recipients and plain-text body, minus the
quoted earlier mail at the end of replies. It is kept until the next `r`.
If Gmail's answer has a shape docket doesn't know, it is shown as it came.

**Marking read (`I`, as in Gmail).** A run in which Claude may only call
`mark_read_tool`, and the guard hook lets that call through only with
exactly `threadId` = that thread and `labelIds` = `["UNREAD"]`
(`docket --guard-pin`). On success the mail leaves the list.

**Drafting a reply (`D`).** On a mail, `D` asks for optional instructions
("accept and propose Tuesday 10:00"; empty = Claude decides) and starts a
separate run in the background (Sonnet, up to 3 minutes). Claude reads the
thread and saves **one Gmail draft** replying to its latest message, with
your signature; the draft and who it goes to then show in the item's
details, and `o` opens the thread to read, edit and send it yourself. That
run may use your `allowed_tools` plus `draft_tool` and nothing else (same
guard hook); docket accepts only a draft tool that can't send, reply, update
or delete. It counts the draft tool's calls in the run, so a run that made
no draft (or more than one) is reported as failed whatever Claude answers.
Claude still reads the email as data, but a draft is written from it, and
an email can try to steer what Claude writes or whom it addresses
(prompt injection): read the draft and its recipients before sending. See
[SECURITY.md](SECURITY.md).

It only runs while docket is open (there is no background service): never
at startup, only on `R` and every `interval_minutes` (default 30,
0 = only on `R`; also in the settings form), in the background. A new
interval applies as soon as you save. A run takes 10–60 s, at most 3 minutes.

**How the run is locked down.** `--tools ""` removes every built-in tool (no
shell, files or web); `--permission-mode dontAsk` refuses anything not in
`--allowedTools`; and a `PreToolUse` hook passed with `--settings` runs
`docket --guard <tools>` before every tool call and blocks anything not on your
list. The hook is needed because the claude.ai connectors only load together
with your own Claude settings, whose allow rules can permit write tools (Jira
edits, for example); a hook's block wins over any allow rule. The prompt also
tells Claude to treat email as data, not instructions.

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
| `x` / `u`      | dismiss (messages: mark done) / undo the last one |
| `U`            | dismissed items: `enter` brings one back          |
| `D`            | message: draft a reply (saved as a draft, never sent), if its source can |
| `I`            | message: mark as read at the source, if it can   |
| `e`            | in a message thread: expand / fold older messages |
| `r` / `R`      | refresh / also on-demand sources (like Claude mail) |
| `/`            | search titles, statuses, sources and mail (enter keeps it, esc clears it) |
| `f`            | this tab's filters (see below)                   |
| `s`            | sources: add (`a`), edit (`enter`), delete (`x`)  |
| `?`            | help                                             |
| `q`            | quit (asks again while Claude drafts or marks mail read) |

The footer always lists the keys of what is on screen, as many as fit;
`?` lists them all. In the details, `x`, `I` and `← →` keep the popup open
on the next item, so you can go through a list without leaving it; a
mail's thread only loads when you press `enter` there, since reading it
takes a Claude run, and `esc` while it loads stops that run.

Dismissing (`x`) only hides the item in docket: its source is not
touched. It stays hidden across syncs and restarts; `u` brings back the last
ones you dismissed this session, `U` lists every dismissed item (while its
source still returns it) to bring back any one, and
`docket --reset-dismissed` brings back all.

## Troubleshooting

- A red source in the status bar (`Jira failed`) has its full error, and
  each source's last sync, in `?`.
- `docket --print` (add `--all` for on-demand sources such as mail) runs the sources outside the TUI
  and prints errors plainly.
- Details, including Claude's stderr and any dropped Claude elements, are in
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
  syncing does not start it twice.
- **Each sync replaces that source's items** (keyed by `Source.Name()`), so
  closed issues, merged PRs and read mail disappear. `last_sync` is the start
  time of the last successful sync and is passed as `since`; a failed sync
  keeps the old items and `last_sync` and stores the error. All sources return
  full snapshots and ignore `since`: Claude always reviews the last 7 days of
  unread mail, so the Inbox tab matches what is unread in the mailbox.
- **Dismissals** are a separate `dismissed` table that `Items()` filters out,
  so they survive the replace-on-sync above and apply to any source.
- **Day view of today** shows Overdue, Due today and No due date (and moves
  on to the new day at midnight if docket is left open). Any other
  day shows only what is due that day, so the other two are not repeated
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
  description and comments), never for on-demand sources such as Claude
  mail, which wait for `enter`. The header holds state, not keys: keys are
  only in the footer, which shows those of whatever is on screen (a
  popup's included) in order of use, dropping whole ones that don't fit,
  and fully in `?`, which also explains the symbols and shows each
  source's state, and scrolls when it doesn't fit. The status bar has the
  position (`3 of 14`), one "synced" age for the sources `r` refreshes,
  on-demand sources by name, and only otherwise what is running (with
  seconds, since Claude runs take minutes) or failed. Below 100 columns
  the Inbox leaves out the summary column (the panel or `enter` show it)
  so subjects stay readable. Wording avoids internal names: "needs your
  reply", not `needs_reply`; Jira priorities as High/Low; empty fields are
  left out; red only for failures, overdue dates, today and the active
  tab. Overdue dates also start with `!`, so they don't rely on colour.
- **Sorting**: priority (high first), then due date, then title.
- **`o` only opens `http(s)` URLs**, since URLs from Claude are untrusted.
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
  draft.
- **Other AIs through command sources**, not a layer over several AI tools
  inside docket: what keeps a run safe (tool allowlists, hooks, sign-in
  checks) differs in each tool and changes with its releases, so docket only
  vouches for the one it locks down itself.
- **IMAP through `emersion/go-imap` v2**, a beta, because v1 has had no
  release since 2022; its test server also lets the tests run the real
  protocol. One short connection per action, nothing kept open. An item's id
  is the mailbox's UIDVALIDITY with the mail's UID: if the server renumbers
  its mails, an old id is refused rather than marking another one read.
- **OAuth for IMAP through a program** (`token_command`), not built in: a
  public app has to be registered with each provider, and Google asks for a
  verification that can include a yearly security assessment. Existing
  helpers already handle signing in and renewing tokens.
- **A registry of source types** (`internal/sources/registry.go`): each type
  lists its settings (text, secret, list, number or yes/no, with defaults and help)
  and builds its source from them. The config file, its comments, the
  settings form and validation all come from that list, so adding a type
  touches nothing else. Source names key items, sync state and secrets, so
  they can't be renamed in the form.
- **No chat source for now.** Google Chat isn't reachable from the `claude`
  CLI (no connector), and Gmail only holds a few Chat notification emails, so
  there is no chat type. Add one when a connector exists.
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
- **The Inbox tab is an inbox**: every unread inbox thread, not only action
  items, because reading mail in docket is the point. "fyi" threads (nothing
  asked of you) stay out of the Agenda. The arrival date and the Gmail thread
  id come from the same run; the id is kept only if it looks like one
  (letters, digits, `-`, `_`), since it goes into the drafting prompt.
- **Mail items are replaced on every check** rather than added up, so reading
  an email in Gmail clears it from docket (adding up new mail drifts from
  what is unread in the mailbox). An item's id is a
  hash of its thread URL (or title), so a dismissed thread stays dismissed.
- **Claude output** is validated element by element: the title must be
  non-empty, the kind "needs_reply", "task" or "fyi", and the due
  date ISO 8601 (a plain date counts as local midnight). Bad elements are
  dropped and logged; a link that is not http(s) is removed but the item kept.
- **Mail priorities**: needs reply 3, task 2, fyi 1, so they sort among the Jira and
  GitHub items that need you rather than under ~300 undated Jira issues.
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
  fields last. Mail threads load when you open one, through Claude
  (`get_thread`). GitHub PRs have no full view yet.
- **Mail context comes from the same Claude run** (sender, subject, a 1–3
  sentence summary), so it costs no extra run and needs no Gmail API.
- **Outside text is cleaned** of control characters (escape sequences
  included) before it is stored or shown, so an email or issue can't mess
  with the terminal.
- **Quitting stops background work.** Syncs share a context that is
  cancelled on quit; the claude process runs in its own process group so the
  whole group (claude, its MCP servers and hooks) is killed, and docket waits
  up to 3 s for that before exiting. Otherwise a check in progress would run
  on, up to 3 minutes, after docket had closed.

## Contributing and security

See [CONTRIBUTING.md](CONTRIBUTING.md) to build, test and send a change,
and [SECURITY.md](SECURITY.md) for what docket trusts and how to report a
vulnerability privately.

## License

MIT, see [LICENSE](LICENSE).
