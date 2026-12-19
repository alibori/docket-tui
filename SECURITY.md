# Security

## Reporting a vulnerability

Please report it privately: on GitHub, open the repository's **Security**
tab and choose **Report a vulnerability**. Don't open a public issue. Say
what an attacker controls (an email, an issue, a program's output…), what
they get, and how to reproduce it.

Fixes go into the latest release only.

## What docket trusts

docket runs on your machine with your tokens, and shows text written by
other people. Everything a source returns (API JSON, a command's output,
an email) is treated as untrusted:

- Text from outside is cleaned of control characters, terminal escape
  sequences and bidirectional overrides before it is stored or shown.
- `o` opens only `http(s)` links, without a shell.
- Values that end up in a search or a prompt (GitHub org names, Gmail
  thread ids, Jira issue keys) are checked against a strict pattern first.
- Tokens live in the OS keyring (or `$DOCKET_<NAME>_<KEY>`), never in
  `config.toml`, and are never logged. The config file is written with mode
  0600, the cache and log directories with 0700.
- Command sources run without a shell and with a time limit. An item's id
  is passed as one argument, and refused if it starts with `-`.
- docket never writes to a source, except two actions on messages, each only
  when you press its key: marking one read (`I`) and saving a reply draft
  (`D`). An `imap` source only ever sets the read flag of that one mail;
  everything else opens the mailbox read-only, always over verified TLS. Its
  `token_command` runs like a command source, and the token it prints is
  never logged or shown. For
  a command source they are off until you name a program, and what that
  program does is yours to trust: docket can't check that it only drafts.

docket itself runs no AI.

## The Claude mail add-on

`docket-claude-mail`, a separate program you can plug in as a command
source, runs your `claude` CLI on your unread mail, with
your mail connector. That is a language model reading text that anyone can
send you, so it is locked down in layers (see its
[README](cmd/docket-claude-mail/README.md)):

1. Only your claude.ai subscription, unless you set `sign_in = "any"`: API
   keys, tokens, other endpoints and cloud providers are removed from its
   environment, refused by a check of `claude auth status`, and the run is
   killed if it starts with any other credential.
2. No built-in tools (`--tools ""`), `--permission-mode dontAsk`, and
   `--allowedTools` limited to what that run needs.
3. A `PreToolUse` hook (`docket-claude-mail --guard`) blocks every other
   tool call, whatever your own Claude settings allow, and blocks if it can't run at
   all. Marking read is pinned to one thread and the `UNREAD` label.
4. Tool names are checked before every run: read tools must not
   look like they write, the draft tool must only make drafts.
5. It checks what happened from the tool calls themselves, not from
   Claude's answer (exactly one draft, the thread as the tool returned it).
6. Each run has a timeout just under 3 minutes and its own process group,
   killed when docket stops the add-on (on quit, or when you close the mail).

### Known limits

- **Drafts are written from untrusted mail.** An email can try to steer
  what Claude writes in a reply draft, or whom it addresses. A draft is
  never sent by docket or the add-on, and its recipients show in the item's details:
  read both before you send it.
- **Read tools are checked by name.** `allowed_tools` refuses names with
  words like send, delete or label, but a write tool with an innocent name
  would pass that check: list only tools you know are read-only.
- **Links come from mail.** A link Claude returns may carry data in its
  address; opening it (`o`) sends that to the site.
- **It depends on the `claude` CLI.** The checks above read the CLI's
  output formats, which may change between releases.
