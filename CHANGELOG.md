# Changelog

All notable changes. Versions follow [Semantic Versioning](https://semver.org);
before 1.0, a minor version may change behaviour.

## 0.9.0

### Added
- Standup: `S` writes what you finished since the last working day (GitHub,
  Jira), what is for today and what needs attention, to edit (`e`) and copy
  (`y`). `docket --standup` prints it.
- GitHub sources can show reviews asked of your teams, not only of you: set
  Team reviews to yes (`team_reviews = true`). Off by default.

### Changed
- `#` also marks the mail thread read before it moves it to the trash.
- `I` and `#` take a message off the list at once and work in the background;
  if the server fails, it comes back. `I` marks the unread mails docket lists:
  ones left out by age, or past the newest 100, stay unread.

### Fixed
- Marking a Gmail thread read no longer waits for a slow search of the whole
  mailbox.
- HTML mail shows as text without stray tags or style sheets, with bullets and
  link addresses. Mails whose plain part is full of long image and link
  addresses, like Atlassian's digests, show their HTML part instead.

## 0.8.0

### Added
- The Day view of today has a Next dues section, below Due today: the work
  due in the next 7 days, by date. Meetings stay in the Calendar.

## 0.7.0

### Added
- GitHub sources also show the open issues assigned to you, in the Issues
  tab, due when their milestone is. On by default: set `issues = false` in
  the source's settings to leave them out.
- Jira sources work with Jira Data Center and Server (8.14 or later): set
  Data Center to yes and use a personal access token. The email is now only
  required for Jira Cloud.
- Calendars: an `ics` source reads a calendar's secret ICS address (Google,
  Outlook, iCloud). Its meetings show only in the Agenda, today's under
  Calendar at the top of the Day view, never as overdue. Command sources can
  send `kind = "event"` too.

### Changed
- Unread mail is grouped by thread, as Gmail does: one item per
  conversation, named by its newest mail, so a new reply brings back a
  dismissed thread. The details show the whole thread, and `I` and `#` act
  on all of it.

### Fixed
- The footer keeps the Agenda's view keys (`← → day`) when a mail is
  selected. A mail's own keys pushed them off the end.

## 0.6.1

### Changed
- The README is shorter. The manual is now in `docs/`, with screenshots, and
  the downloads include its text.

### Fixed
- In `docket --demo` every item opens its own details. All issues and pull
  requests showed the same bug, and all mails the same thread.
- When a reply can't be saved as a draft, the footer starts with the file that
  has your text. Its path was cut off on macOS, where temporary folders are long.

## 0.6.0

### Removed
- **The `docket-claude-mail` add-on.** Mail sources that run it work only as
  long as you keep the program from the 0.5.0 downloads, which gets no more
  fixes. Instead, use an `imap` source (unread mail, without AI) or a command
  source around the AI of your choice.

### Changed
- Jira and GitHub sources refresh every 5 minutes, existing ones too. Set
  their new `interval_minutes` to 0 for only at start and on `r`, as before.

### Added
- **Bitbucket Cloud source**: pull requests waiting for your review and your
  own, with builds, reviews and details. Press `s`, `a`, Bitbucket.
- **Pull request details**: `enter` on a GitHub pull request, or the side
  panel, shows its failing checks, description, reviews and last comments.
- **Picked for today**: `p` puts an item at the top of today's Day view, in
  the order you pick, until you press `p` again or it is done.
- **Snooze**: `z` hides an item until tomorrow, `Z` until next Monday. `U`
  lists them with the dismissed ones.
- **Desktop notifications** for what newly needs you and, if you want, all new
  mail: press `s`, then `→`, to turn them on and test them. Off by default.
- **Mail over IMAP can be handled in docket**: `#` moves a mail to the trash,
  `D` opens your editor and saves your reply as a draft (never sent), and `L`
  adds a Gmail label.
- **`docket --update`** replaces docket with the latest release.
- **Gmail with a browser sign-in** (experimental), for accounts without app passwords: fill
  in a Google client ID and secret of your own in the `imap` source, then
  press `o` in the list of sources. See the README.

### Fixed
- A dismissed item comes back when it asks for you again: a review requested
  once more, or your pull request whose checks now fail. It stayed hidden for good.
- Notices in the footer, like "Settings saved.", go away after 10 seconds, so
  the keys show again. Failures stay until you press a key.
- A source deleted while it was syncing no longer comes back.
- A source edited while it was syncing is checked again right away with its
  new settings.

## 0.5.0

### Moved out
- **The `claude-mail` source type is now a separate program,
  `docket-claude-mail`**, plugged in as a command source, so docket itself
  runs no AI. It is in the same downloads and works as before; new is
  `sign_in = "any"`, for API keys and other sign-ins. To move yours:
  1. Run `docket-claude-mail init` and copy your `command`, `allowed_tools`,
     `draft_tool` and `mark_read_tool` from `config.toml` to the file it
     writes.
  2. In `config.toml`, keep the source's name (it keeps what you dismissed)
     and replace its settings with the ones in the
     [add-on's README](https://github.com/alibori/docket-tui/blob/v0.5.0/cmd/docket-claude-mail/README.md#set-up).

### Added
- **Profiles**: `docket --profile work` opens a separate docket with its own
  sources, tokens, cache and hidden items; add `--create` the first time.
  Without the flag nothing changes.
- `imap` sources: unread mail from any IMAP server, without AI, with
  an app password or OAuth (`token_command`).
- Command sources can show an item in full, mark a message read and draft a
  reply, with `details_command`, `mark_read_command` and `draft_command`.
- Command sources can be `on_demand` (slow or costly programs, such as an
  AI) and mark items as read by AI (`inferred`).
- Command source items can have a `ref`: what the commands get instead of
  their `id`.
- `examples/` has command source adapters for GitLab and Linear.
- The status bar shows docket's version.
- The settings form scrolls when it has more fields than the window has rows.

### Changed
- A command source's program that must stop gets SIGTERM, and is killed only
  if it is still running 2 seconds later.
- The footer offers `D` and `I` only for sources that can draft or mark read.
- A first run starts without sources instead of with GitHub; existing
  configs are not touched.
- Messages about drafting and mail no longer name Claude.

## 0.4.0

### Added
- `--version` prints the version.
- `o` uses `$BROWSER` when it is set (WSL, minimal Linux).
- SECURITY.md, CONTRIBUTING.md, release binaries for Linux and macOS.

### Changed
- The log moves to `docket.log.old` past 10 MB.
- Mail from earlier years shows its date day first ("2 Jan 25").
- On short terminals the month grid shows only day numbers, so every week fits.
- The Day view of today moves on to the new day at midnight.
- `--demo` no longer writes a `config.toml` on a first run.
- Configs from before named sources (`[jira]`, `[github]`, `[claude]`) are
  no longer converted.

### Fixed
- Crash on `j` then `enter` in an empty dismissed list (`U`).
- Crash when pasting on the sources list or type screen.
- Error messages from sources could carry terminal escape sequences to the
  screen.
- A dismissal, undo or settings save right before quitting could be lost.
- GitHub Enterprise without a token used gh's github.com token.
- A source name that isn't a bare TOML key made the saved config unreadable.

### Security
- The Claude tool guard now blocks when the guard itself can't run.
- docket only reads and deletes a long tool result inside Claude's own
  config folder.
- Bidirectional override characters are removed from outside text.
- Dropped mail elements are no longer written to the log.

## 0.3.0

- Reworked TUI: focus on one list at a time, fewer keys, works on narrow
  terminals; dismissed items list (`U`); wider detail panel.
- Themes can set an error colour.

## 0.2.0

- User themes (`themes/<name>.toml`).

## 0.1.0

- First version: Jira, GitHub, mail through the `claude` CLI and command
  sources, shown by day, week and month, with an SQLite cache.
