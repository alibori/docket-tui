# Command sources

A `command` source runs a program at start, on `r` and every
`interval_minutes` (0 = only then), and shows what it prints: a JSON array
of items. Use it for anything docket has no type for.

```toml
[sources.linear]
type = "command"
label = "Linear"
command = "LINEAR_TEAM=web ~/bin/linear-to-docket --mine"   # no shell: put pipes in a script
kind = "issue"           # for items that don't say: issue, review, change, message or event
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
| `kind`     |          | `issue`, `review`, `change`, `message` or `event` (Agenda only); decides the tab |
| `status`   |          | free text, e.g. `In Progress`; messages: `needs reply`, `task` |
| `stage`    |          | `todo`, `doing` or `done` (done issues are hidden by default)  |
| `priority` |          | 0 (none) to 5 (highest)                                        |
| `due`      |          | ISO 8601 date or date-time; an event's start                   |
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

- [`examples/gitlab`](../examples/gitlab): merge requests, issues and to-dos,
  through the `glab` CLI.
- [`examples/linear`](../examples/linear): the issues assigned to you, through
  Linear's API.

## Details, mark read and drafts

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

## Mail with an AI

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
