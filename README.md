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
today are Jira, GitHub, Bitbucket, mail over IMAP and calendars (ICS).
None is set up for you, and you only need the ones you use.

The aim is to keep the trackers and the mailbox closed: you read things in
docket and only open the browser (`o`) to act. It never changes anything in
your sources, except for messages, and there only when you press the key:
`D` saves a reply draft (never sent), `I` marks as read, `L` adds a Gmail
label and `#` marks a mail thread read and moves it to the trash.
`docket --demo` shows made-up items if you want to look around first.

> **Early days:** docket is new and has had little use beyond its author's own
> setup. Before 1.0, a minor version may change behaviour (see the
> [changelog](CHANGELOG.md)). Bug reports are very welcome.

<p align="center"><a href="docs/screenshots.md"><img src="docs/screenshots/day.png" alt="The Day view: today's meetings, overdue items, items due today, in the next 7 days and without a due date, with the selected one's details on the right" width="900"></a></p>

[More screenshots](docs/screenshots.md): every view, the details and the settings.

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

## Quick start

1. `docket --demo` shows docket with made-up items.
2. Run `docket`, press `s`, then `a`, and choose a source. The form says what
   each one needs, and [Sources](docs/sources.md) how to get its token.
3. Press `r` to refresh, `?` for help and `q` to quit.

## Sources

| Type        | Shows                                                               | Tab    |
| ----------- | ------------------------------------------------------------------- | ------ |
| `jira`      | Jira Cloud or Data Center issues matched by a JQL search                           | Issues |
| `github`    | pull requests waiting for your review, your own, and issues assigned to you | Code, Issues |
| `bitbucket` | Bitbucket Cloud pull requests waiting for your review, and your own | Code   |
| `imap`      | your unread mail, from any IMAP server                              | Inbox  |
| `ics`       | the meetings of a calendar, from its secret ICS address             | Agenda |
| `command`   | whatever a program prints as [JSON](docs/command-sources.md)        | its `kind` |

You can have several of one type. Tokens are kept in the OS keyring, never in
the config file.

Mail is read with a beta IMAP library (`go-imap` v2); if your server
misbehaves, please [open an issue](https://github.com/alibori/docket-tui/issues).

## Main keys

| Key                 | Action                                              |
| ------------------- | --------------------------------------------------- |
| `1` `2` `3` `4`     | tabs: Agenda, Issues, Code, Inbox                   |
| `d` `w` `m`         | Agenda by day / week / month                        |
| `↑` `↓`, `enter`    | move, open details                                  |
| `o`                 | open in the browser                                 |
| `p`                 | pick to work on today                               |
| `x` / `z`           | dismiss / snooze until tomorrow, in docket only     |
| `/` / `f`           | search / filters                                    |
| `S`                 | standup: what you finished and what is next, to copy |
| `r`                 | refresh                                             |
| `s`                 | settings                                            |
| `?` / `q`           | help / quit                                         |

All of them, and troubleshooting: [Keys](docs/keys.md).

## Documentation

- [Configuration](docs/configuration.md): flags, files, profiles,
  `config.toml`, themes, notifications.
- [Sources](docs/sources.md): setting up GitHub, Bitbucket, Jira and mail.
- [Command sources](docs/command-sources.md): plug in any program, or an AI
  that reads your mail.
- [Screenshots](docs/screenshots.md): every screen.
- [Keys](docs/keys.md): every key, and troubleshooting.
- [Design decisions](docs/design.md): why docket works the way it does.

## Contributing and security

See [CONTRIBUTING.md](CONTRIBUTING.md) to build, test and send a change,
and [SECURITY.md](SECURITY.md) for what docket trusts and how to report a
vulnerability privately.

## License

MIT, see [LICENSE](LICENSE).
