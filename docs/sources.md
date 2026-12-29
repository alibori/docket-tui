# Sources

docket shows what its **sources** return. Each source has a type and a name
you choose; you can have several of one type (two Jira sites, two mail
accounts), and they share their tab, each row labelled with its source.

| Type          | Shows                                                  | Tab    |
| ------------- | ------------------------------------------------------ | ------ |
| `jira`        | Jira Cloud or Data Center issues matched by a JQL search              | Issues |
| `github`      | pull requests waiting for your review, your own, and issues assigned to you | Code, Issues |
| `bitbucket`   | Bitbucket Cloud pull requests waiting for your review, and your own | Code |
| `imap`        | your unread mail, from any IMAP server                 | Inbox  |
| `ics`         | the meetings of a calendar, from its secret ICS address | Agenda |
| `command`     | whatever a program prints as JSON, see [Command sources](command-sources.md)          | its `kind` |

Every setting is in the example in [Configuration](configuration.md#settings-and-configtoml).

## GitHub

The token is the source's own (set with `s`) or else comes from `gh auth token`
(run `gh auth login` once), falling back to `$GITHUB_TOKEN`. It needs read access to the repos (`repo` scope for private
ones; authorise it for orgs that use SSO). docket shows:

- **Review requests** (kind `review`): open PRs where your review is requested
  directly (`user-review-requested:@me`), status "review requested". If your
  company asks teams for reviews (`CODEOWNERS`), set `team_reviews = true` to
  show those too.
- **Your open PRs** (kind `change`), with CI and review state, e.g.
  `CI ✓ · approved`, `CI ✗ · changes requested`, `draft · CI … · review pending`.
- **Issues assigned to you** (kind `issue`, the Issues tab), open ones, due
  when their milestone is. Set `issues = false` to leave them out.

`enter` on a PR loads which checks fail, its description, reviews and the
last 20 comments (those on the code with their file and line), author, branch
and size. The side panel loads it too once the selection rests on a PR; it is
kept until the next `r`. Markdown shows as written, and the diff is not there:
`o` opens the PR for that. On an issue it loads its description, labels,
milestone and last 20 comments.

For the [standup](keys.md#standup) it looks up your PRs merged since the last
working day, and those of others you reviewed.

`orgs` limits all of these to some orgs or users. PRs, and issues without a
milestone, have no due date, so they appear under "No due date" in the Day
view.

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

For the [standup](keys.md#standup) it looks up the issues assigned to you that
were done since the last working day, whatever your `jql`. Data Center only
knows when an issue was resolved, so one closed without a resolution is missed
there.

`enter` on an issue loads its description, last 3 comments, type, assignee,
reporter, labels and sprint (about 0.2 s; kept until the next `r`). Scroll
the popup with `↑ ↓` or `space`.

**Jira Data Center or Server** (a Jira your company runs, 8.14 or later):
set Data Center to yes, leave the email empty, and use a personal access
token from your Jira profile → Personal Access Tokens. The site must be
reachable over https. Descriptions and comments show Jira's wiki markup as
written (`*bold*`, `{code}`). On some versions the sprint field has another
format, and then sprint end dates are not shown.

## Mail over IMAP (`imap`)

Press `s`, choose Mail (`imap`) and fill in your provider's IMAP server,
your address and an **app password** (most providers refuse your normal one
here; look for "app passwords" in the account's security settings. Gmail
only offers them with 2-step verification on). The password is kept in the
OS keyring. Connections are always encrypted: TLS from the start, or
STARTTLS on port 143.

docket talks IMAP through `go-imap` v2, which is still a beta (see
[design](design.md#mail) for why). The tests run the real protocol against an
in-memory server, but a server with unusual replies may trip it: if a mail
source fails, the footer names it and the log has the details; please open
an issue with them.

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
at start, on `r` and every `interval_minutes`. Unread mails of one thread are
one item, as in Gmail, titled with the newest one's subject and how many are
unread, like `Re: Plan (3)`; a new reply brings back a thread you dismissed.
Threads are found by the mails' `References` and `In-Reply-To` headers, not
by subject. The side panel, or `enter`, shows the whole thread from this
mailbox, read mails too (its newest 20), as plain text (the first 1 MB of
each mail) with the names of attachments. HTML mails are turned into text,
with each link's address after it, or only its site if the address is long. If the thread can't be found in
time, only the mail is shown. Reading a mail in docket doesn't mark it read.

docket changes the mailbox only on these keys:

- `I` marks the thread's unread mails read: the ones listed, so not those
  older than `days` or past the newest 100.
- `D` opens your editor (`$VISUAL`, else `$EDITOR`, else `vi`; one with its
  own window needs its wait option, like `code --wait`) with the mail quoted.
  Save and quit, and the reply to the thread's newest unread mail is saved in
  your drafts folder, to its sender only and in the same thread. docket **never sends it**: do that in your mail
  app. An unchanged or empty file saves nothing. If the draft can't be saved,
  your text stays in a file that the footer names.
- `#` marks the whole thread read and moves it to the trash, read mails too,
  without asking. `u` doesn't bring it back: move it back in your mail app. Servers that can't move mails
  safely (without `MOVE` or `UIDPLUS`) are refused.
- `L` (Gmail only) adds a label you already have to the thread: to all of its
  mails in this mailbox, read ones too. Type the label's whole name, in
  any case; a nested one is `Parent/Child`. docket doesn't show which labels
  a mail has.

No AI reads this mail, so docket can't tell which ones need you: they show
in the Inbox, not the Agenda. docket doesn't write replies for you, and `o` has no link to open.
For those, have an AI read it: see
[Mail with an AI](command-sources.md#mail-with-an-ai).

## Calendar (`ics`)

Press `s`, choose Calendar (`ics`) and paste the calendar's secret address
in iCal format. Anyone with it can read the calendar, so it is kept in the
keyring, like a token (or set `$DOCKET_<NAME>_URL`). Where to find it:

- **Google Calendar**: settings of the calendar → Integrate calendar →
  Secret address in iCal format.
- **Outlook**: Settings → Calendar → Shared calendars → Publish a calendar,
  then the ICS link.
- **iCloud**: share the calendar as a public calendar; its `webcal://`
  address works.

docket shows the meetings from the start of last month to the end of the
month after next, repeating ones included, in the Agenda only: today's under
Calendar at the top of the Day view, by time, with their time and place as
status. A meeting is never overdue; past days' just drop off the Day view.
Cancelled meetings are left out. One source is one calendar: add one per
calendar. docket only reads it; replying to an invitation is done in the
calendar (`o` opens the meeting's link, if it has one).

Outlook names time zones the Windows way ("Romance Standard Time"); those
times are read as your local time, which is wrong only for a meeting set in
another zone.
