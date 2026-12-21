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
- Values that end up in a search (GitHub org names, Jira
  issue keys) are checked against a strict pattern first.
- Tokens live in the OS keyring (or `$DOCKET_<NAME>_<KEY>`), never in
  `config.toml`, and are never logged. The config file is written with mode
  0600, the cache and log directories with 0700.
- Command sources run without a shell and with a time limit. An item's id
  is passed as one argument, and refused if it starts with `-`.
- docket never writes to a source, except on messages, each action only
  when you press its key: marking one read (`I`), saving a reply draft (`D`,
  never sent) and, for `imap` sources, moving one mail to the trash (`#`) and
  adding an existing Gmail label to a thread (`L`). It never empties the trash.
  Mail is always read over verified TLS. While you write a reply, it is in a
  temporary file only you can read, deleted once the draft is saved. An `imap` source's
  `token_command` runs like a command source, and the token it prints is
  never logged or shown. For
  a command source they are off until you name a program, and what that
  program does is yours to trust: docket can't check that it only drafts.

`docket --update` replaces the program with the latest GitHub release, over
TLS and checked against that release's checksums. The checksums come from
the same place, so this trusts the project's GitHub account. It never runs
by itself.

docket itself runs no AI. A command source of yours may: see
[Mail with an AI](docs/command-sources.md#mail-with-an-ai) for what to watch for.
