# Design decisions

Why docket is the way it is. Read the ones your change touches, and add one for
a choice someone might later undo.

## Screens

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
- **Day view of today** shows Picked, Calendar, Overdue, Due today, Next dues and No due date (and moves
  on to the new day at midnight if docket is left open). Any other
  day shows only what is due that day, so the others are not repeated
  on every day. No due date lists only what needs you (see the Needs me
  filter) or is in progress, and counts the rest with the tab it is in
  ("12 more without a due date: Issues (press 2)"): a tracker's undated
  backlog can run to hundreds of issues and would bury the day. Next dues
  lists the work (not meetings) due in the next 7 days, by date, so what is
  coming shows up before it is due today; a rolling 7 days rather than the
  rest of the week, which would be empty on Sundays.
- **Events are their own kind**, shown only in the Agenda: a meeting is
  neither work assigned to you nor a message. They have their own Calendar
  section in the Day view, by time, and come first in a day of the Week
  view. A past meeting is over, not late (`model.Past`, never Overdue), and
  never needs you, so it never notifies. The time span and place are its
  status, and `Due` is its start, so the cache's schema didn't change.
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
  popup's included) in order of use, dropping whole ones that don't fit;
  the ways out of a search and of the Day or Week (`← →`) come right after
  `?`, so a mail's many keys can't push them out,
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
- **Tabs by kind, not by source**: every item is an `issue`, a `review`
  (someone waits for your review), a `change` (your own pull/merge request)
  or a `message`. The tabs are Agenda (Day/Week/Month across everything),
  Issues (grouped by status: in-progress statuses first, by the tracker's
  status category; within that, each source's `status_order`, then
  alphabetical; by highest priority), Code ("Review requested" and
  "Yours") and Inbox (newest first). Several sources of one kind share a
  tab, and then each row is labelled with its source. Item ids are
  `<source name>:<the source's own id>`. `d w m` always go to the Agenda.
- **The Inbox tab is an inbox**: every unread mail, not only action items,
  because reading mail in docket is the point. Mail that asks nothing of you
  stays out of the Agenda.
- **Sorting**: priority (high first), then due date, then title.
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
- **Source colours** come from the theme's cycle (built-in: blue, purple,
  orange, green, teal, pink), given to the sources in the order they are
  configured.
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

## Standup

- **What was finished is asked of the sources**, when `S` is pressed, not
  worked out from the cache: an item that left it may have been closed,
  reassigned or closed unmerged, and docket sees nothing while it is closed.
  So it needs no history, and only sources that can tell (`Recapper`) are asked.
- **Text to paste, not a view**: many standups are written, and trackers miss
  half of a day's work, so the user edits it. An edited text survives closing
  the popup.
- **At most 5 issues in progress stand in for picks**: trackers count review,
  testing or blocked as in progress, so there can be dozens. Picks and Needs
  attention are never cut: the user chose the first, and hiding overdue work is
  worse than a long list.
- **Mail never goes in**, even if picked: the text is for the whole team.
- **Jira gets a relative time** (`"-1500m"`), since it reads dates in the time
  zone of the user's Jira profile.

## Sync and storage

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
- **Full views are fetched on demand.** Jira descriptions and comments load
  when you open an issue, not for all of them on every sync; Atlassian's rich
  text (ADF) is flattened to plain text with bullets and numbered lists. The
  popup shows the summary, description and comments first and the reference
  fields last. A GitHub PR's is 6 REST calls, so it isn't part of the sync
  either; the failing checks come before the description, since they are what
  you open your own PR for, and there is no diff: a review needs the browser.
- **Single SQLite connection** (`SetMaxOpenConns(1)`), WAL and a busy timeout:
  concurrent syncs serialise their writes; plenty for a personal tool.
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
- **An item's `ref` is apart from its `id`**: the id keys dismissals and must
  never change; what a program needs to find the item again may be something
  else, or missing.
- **Notifications compare a sync with the items stored before it**, in
  `refresh.Run`, so they need no table of their own and what arrived while
  docket was closed is still told at the next start. One per source and sync,
  however many items. They are off by default, since they put titles on the
  desktop; new mail that isn't known to need you is a second switch, also off,
  as a popup for each newsletter would cost the focus docket is for. There is
  no background service to send them from. `system` is there besides
  `terminal` because multiplexers may not pass a terminal's notifications on.
- **Quitting stops background work.** Syncs share a context that is
  cancelled on quit, and docket waits up to 3 s for them. A program runs in
  its own process group, so whatever it started goes too. It gets SIGTERM
  before SIGKILL, so that one which runs others in groups of their own can
  stop them; otherwise they would run on, up to
  3 minutes, after docket had closed.

## Setup and configuration

- **Config problems don't stop docket.** A source with an invalid value or
  an unreachable keyring is left out and named in the footer, so it can be
  fixed with `s`; the others run. Only a file that
  isn't valid TOML stops startup, so the form never overwrites a file it
  couldn't read.
- **A registry of source types** (`internal/sources/registry.go`): each type
  lists its settings (text, secret, list, number or yes/no, with defaults and help)
  and builds its source from them. The config file, its comments, the
  settings form and validation all come from that list, so adding a type
  touches nothing else. Source names key items, sync state and secrets, so
  they can't be renamed in the form.
- **No source is set up on a first run**, not even GitHub, which could work
  without settings through `gh`: docket favours no service, and the first
  screen says how to add one. For the same reason the screens outside a
  source's own settings don't name a service or an AI ("Drafting a reply…").
- **A profile is a whole separate docket**, not a tag on sources: nothing from
  work can show up, be counted or sync in a personal one. It is chosen at
  startup, so no running sync has to be moved to another cache. The default
  profile keeps the original paths and keyring entries, so nothing had to be
  migrated. Each profile has its own keyring service (`docket/<name>`), since
  two profiles may well both have a source called `jira`; for the same reason
  it reads only token variables that name it. An unknown name is
  an error without `--create`, so a typo doesn't open an empty docket.
- **`--demo`** uses an in-memory database and a fake source, so it never
  touches your real cache.
- **`--update` runs only when asked**: docket never looks for new versions by
  itself. It downloads from the GitHub releases, so it needs no Go, API or
  token, and checks the archive against the release's `checksums.txt`: that
  catches a damaged download, not a hijacked GitHub account. A docket built
  between releases is refused, since the latest release may be older.

## GitHub, Bitbucket and Jira

- **GitHub search** uses the issue search API with advanced syntax, so several
  orgs become `(org:a OR org:b)`. Only the first 100 results per search are
  read (logged if there are more).
- **Direct review requests only, unless `team_reviews` is on**: requests to
  your teams can be noisy in large organisations, but where `CODEOWNERS` asks
  teams, the Code tab would be empty without them. With it on, your own PRs are
  left out of that search: your team may be asked to review them, and one id
  can't be both a review and a change.
- **Assigned issues only** (`assignee:@me`), not issues you opened, follow or
  were mentioned in: those are notifications, not work. Their due date is the
  milestone's, GitHub's only date. Their `ref` is the issue's address
  (`acme/web/issues/7`), so details know it's an issue without asking GitHub.
- **PR state** costs 4 REST calls per PR of yours (PR, check runs, commit
  statuses, reviews), 6 PRs at a time. CI is failing if any check run or
  commit status failed (including cancelled/timed out), pending if any is
  still running, passing otherwise. Review state is each reviewer's latest
  approve/request-changes (comments ignored, dismissals reset). If a lookup
  fails the PR still shows, with "state unknown".
- **GitHub priorities**: 3 = needs you (review requested, CI failing or changes
  requested), 2 = ready to merge (approved, CI not pending, not draft), 1 =
  waiting on others.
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
- **Jira Data Center** has no v3 and no `search/jql`: it gets REST v2
  (`/rest/api/2/search`, paged by `startAt`) and its personal access token as
  a bearer token, where Cloud takes email and token as basic auth. A
  `data_center` setting chooses, not a guess from the URL: a wrong guess
  fails with a 401 that points at the token. Wiki markup is shown
  as written, not converted, as GitHub's Markdown is.
- **Jira priorities**: Highest/Blocker/Critical 5, High/Major 4, Medium 3,
  Low/Minor 2, Lowest/Trivial 1; custom priority names count as 0 (none).
- **Jira titles** start with the issue key (`PROJ-123 Summary`) like GitHub
  titles start with `owner/repo#42`, so both are searchable with `/`.

## Mail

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
- **Mail is grouped by thread, as Gmail does**: one item per thread of unread
  mails, named by its newest mail, so a new reply shows a dismissed thread
  again. Threads come from `References`/`In-Reply-To` only: Gmail's
  `X-GM-THRID` isn't read by the IMAP library, and grouping by subject joins
  unrelated "Invoice" mails. `#` and `L` act on the whole thread in the
  mailbox (read mails too), like Gmail's conversation actions; the details
  show it all, so nothing is changed unseen.
- **`I` finds the thread among the unread mails**, as the list does, not with
  the search below, which takes Gmail long. Read mails need no change; the cost
  is that unread ones the list leaves out (`days`, newest 100) stay unread.
- **`I` and `#` hide the message before the server answers**, because a
  connection, a sign-in and a search take seconds. It is only hidden: the
  cache drops it once the server agreed, so after a failure or a quit it is
  still there.
- **`#` marks the thread read too**, so the trash holds no unread mail and no
  second key is needed. It does so before the move, which gives the mails new
  UIDs: if the move then fails, they stay in the inbox, read.
- **HTML mail goes through a parser** (`golang.org/x/net/html`): regexps left
  tags and style sheets on screen. A plain part with tags in it gives way to
  the HTML part, since some senders put HTML in both, and so does one with long
  `[https://…]` addresses, which programs write for every image and link; an
  address someone typed stays whole. A link shows where it
  really goes, unless its text says so already.
- **A thread is found in one search**, all its ids ORed: Gmail doesn't index
  header searches and reads the whole mailbox for each, so one search per id
  ran past the time limit. If finding the thread fails, the details show the
  mail alone rather than an error: reading it matters more than its thread.
- **Deleting is a move to the trash**, of the whole thread. Without `MOVE` and `UIDPLUS` it is refused,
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
- **Mail priorities**: needs reply 3, task 2, fyi 1, so they sort among the Jira and
  GitHub items that need you rather than under ~300 undated Jira issues.

## Calendar

- **A secret ICS address, not CalDAV or OAuth**: Google, Outlook and iCloud
  all give one, so one read-only type covers them with nothing to register
  and nothing to sign in to. It is a secret (anyone with it reads the
  calendar), so it goes to the keyring; errors drop it, since Go's HTTP
  errors start with the whole address.
- **`emersion/go-ical`** (and `teambition/rrule-go` under it) parses the file
  and repeats events: same author as go-imap, small, pure Go. Repeats are
  expanded from the start of last month to the end of the month after next,
  what the Month view can reach in a step; a moved occurrence replaces the
  one it was by UID and `RECURRENCE-ID`. An occurrence's id is its UID and
  start, so dismissing one meeting leaves the next week's.
- **Unknown time zone names are read as local time**: Outlook writes Windows
  names Go doesn't know. Right unless a meeting was set in another zone; a
  table of Windows names (CLDR's windowsZones) is the upgrade.

## Command sources and AI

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
- **No AI in docket itself.** An AI can read mail through a command source, the
  protocol anyone can use, so docket favours none. It had an add-on that ran
  the `claude` CLI, removed after 0.5: its safety checks depended on output
  of that CLI that isn't a stable interface.

## Security

- **Secrets in the OS keyring** (`zalando/go-keyring`, pure Go, so the binary
  stays static), one entry per source and field. An empty secret field in the
  form keeps the stored one; deleting a source deletes its secrets.
- **`o` only opens `http(s)` URLs**, since URLs from sources are untrusted.
- **Outside text is cleaned** of control characters (escape sequences
  included) before it is stored or shown, so an email or issue can't mess
  with the terminal.
