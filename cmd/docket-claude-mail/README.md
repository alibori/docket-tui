# docket-claude-mail

An add-on for [docket](../../README.md): your unread mail, read by your own
`claude` CLI through a mail connector. docket runs it as a
[command source](../../README.md#command-sources).

**Experimental.** It relies on details of the `claude` CLI that are not a
stable interface (`claude auth status --json`, the stream-json events, how
it saves long tool results), so a new Claude Code release can break it.
Tested with Claude Code 2.1.352.

Its defaults are the claude.ai **Gmail** connector's tools. Listing unread
mail works with any mail connector; reading a thread, marking it read and
drafting a reply pass Gmail's argument names (`threadId`, `labelIds`,
`replyToMessageId`), so those need a connector with the same ones.

## Set up

1. Install it next to docket: it is in the release downloads, `make install`
   builds both, or

   ```sh
   CGO_ENABLED=0 go install github.com/alibori/docket-tui/cmd/docket-claude-mail@latest
   ```

2. Connect your mail to Claude (the claude.ai Gmail connector) and check it
   is listed by `claude mcp list`.
3. Run `docket-claude-mail init`. It writes
   `~/.config/docket/claude-mail.toml` (under `$XDG_CONFIG_HOME` if set);
   check it, above all `allowed_tools`.
4. Add the source to docket's `config.toml`, or with `s`:

   ```toml
   [sources.mail]
   type = "command"
   label = "Mail"
   command = "docket-claude-mail list"
   details_command = "docket-claude-mail details"
   mark_read_command = "docket-claude-mail read"
   draft_command = "docket-claude-mail draft"
   kind = "message"
   on_demand = true
   interval_minutes = 30    # 0 = only on R
   ```

5. Press `R`. (`docket-claude-mail list` in a terminal does the same check
   and prints any problem.)

For a second account, write a second file with
`docket-claude-mail --config ~/.config/docket/work-mail.toml init` and add
`--config ~/.config/docket/work-mail.toml` before `list`, `details`, `read`
and `draft` in its source.

## Settings

| Setting          | Meaning                                                        |
| ---------------- | -------------------------------------------------------------- |
| `command`        | how to start Claude: a name on `$PATH` or a full path, optionally after `VAR=value`, like an alias: `CLAUDE_CONFIG_DIR=$HOME/.claude-alt claude` |
| `sign_in`        | `subscription` (default) or `any`, see below                   |
| `allowed_tools`  | the tools Claude may read mail with; list only read-only ones, including the one that fetches a thread (`…get_thread`) |
| `draft_tool`     | the tool that saves a reply draft (`D`); `""` = off            |
| `mark_read_tool` | the tool that removes the UNREAD label (`I`); `""` = off       |

Tools are refused unless they are named `mcp__…`; read tools also if their
name has a word like send, reply, draft, label, delete or update.

### Which account it uses

With `sign_in = "subscription"` it runs only on your **claude.ai
subscription**, so that a key left in your environment never turns into a
bill:

1. `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_BASE_URL` and the
   Bedrock/Vertex/Foundry switches are removed from Claude's environment
   (also if you put them in `command`).
2. Before each run it asks `claude auth status --json` (no model call) and
   refuses unless that reports `authMethod: claude.ai` on `firstParty`. This
   also catches keys from an `apiKeyHelper` or an `env` block in your Claude
   settings.
3. It reads Claude's `init` event and kills the run at once if
   `apiKeySource` is anything but `"none"`, or if no `init` event arrives.

With `sign_in = "any"` none of the three apply: Claude uses whatever sign-in
it has, and an API key or cloud provider is **billed for every run**. The
claude.ai connectors need a claude.ai sign-in, so you then also need a mail
MCP server of your own. Everything under "How the run is locked down" applies
either way.

Check that your plan's terms allow running Claude this way.

## What it does

**Listing.** Claude (Haiku) lists your unread inbox threads of the last 7
days, at most 50, with sender, subject and a short summary, and marks the
ones that need a reply or an action; only those show in docket's Agenda. Each
check replaces the list, so mail you have read disappears. It takes 10–60 s,
at most 3 minutes, and runs only on `R` and every `interval_minutes` while
docket is open.

**Reading a mail (`enter`).** A short run in which Claude may only call the
`get_thread` tool, and only on that thread. You see the tool's own output, not
Claude's account of it: every message with sender, date, recipients and
plain-text body, minus the quoted earlier mail at the end of replies. An
answer in a shape it doesn't know is shown as it came.

**Marking read (`I`).** A run in which Claude may only call `mark_read_tool`,
with exactly `threadId` = that thread and `labelIds` = `["UNREAD"]`.

**Drafting a reply (`D`).** A run (Sonnet) that may use `allowed_tools` plus
`draft_tool`. Claude reads the thread and saves **one draft** replying to its
latest message, following your instructions if you gave any. It is never sent:
read it, and whom it addresses, before you send it yourself, since an email
can try to steer what Claude writes (prompt injection). The draft tool's calls
are counted, so a run that made no draft, or more than one, is reported as
failed whatever Claude answers.

The log is `~/.local/state/docket/claude-mail.log` (under `$XDG_STATE_HOME`
if set).

## How the run is locked down

`--tools ""` removes every built-in tool (no shell, files or web);
`--permission-mode dontAsk` refuses anything not in `--allowedTools`; and a
`PreToolUse` hook passed with `--settings` runs
`docket-claude-mail --guard <tools>` before every tool call and blocks
anything not on the list. The hook is needed because the claude.ai connectors
only load together with your own Claude settings, whose allow rules can permit
write tools (Jira edits, for example); a hook's block wins over any allow
rule. The prompt also tells Claude to treat email as data, not instructions.
See [SECURITY.md](../../SECURITY.md) for the known limits.

## Design decisions

- **Claude's output** is validated element by element: the title must be
  non-empty, the kind `needs_reply`, `task` or `fyi`, and the due date ISO
  8601. Bad elements are dropped and logged; a link that is not http(s) is
  removed but the item kept.
- **An item's id is a hash** of its thread id (or else its link, or title),
  the same one docket 0.4 made, so a dismissed thread stays dismissed. The
  thread id itself goes to docket as `ref`, and only if it looks like one
  (letters, digits, `-`, `_`), since it ends up in a prompt.
- **Sender, subject and summary come from the listing run**, so they cost no
  extra run and need no Gmail API.
- **Priorities**: needs reply 3, task 2, the rest 1, so they sort among the
  Jira and GitHub items that need you.
- **Subscription only by default**: an API key lying around in the
  environment must not become a bill for a check that runs every half hour.
  `any` exists because which account you use is your choice.
- **Runs stop after 170 s**, just before docket's own 3 minutes, so you see
  the real reason.
