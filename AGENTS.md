# docket — agent instructions

docket is a terminal planner in Go: issues, code reviews and mail from
configured sources (Jira, GitHub, IMAP mail, ICS calendars, any JSON command), shown by day, week and month. `README.md` is a short
introduction; the manual and the design decisions are in `docs/`. They aren't
loaded for you: open the ones your change touches before you plan, and update
them in the same change.

| File                      | Holds                                                   | Read and update it when you change |
| ------------------------- | ------------------------------------------------------- | ---------------------------------- |
| `README.md`               | what docket is, install, source types, main keys        | install, the list of source types, a main key |
| `docs/configuration.md`   | flags, files, profiles, `config.toml`, themes, notifications | a flag, path, setting, theme colour or notification |
| `docs/sources.md`         | setup and behaviour of GitHub, Bitbucket, Jira, IMAP    | a built-in source                  |
| `docs/command-sources.md` | the JSON protocol, item fields, optional commands, mail with an AI | command sources or `model.Item` |
| `docs/keys.md`            | every key, pick/dismiss/snooze, troubleshooting         | a key, or what a user does when something fails |
| `docs/screenshots.md`     | a picture of every screen, taken with `--demo` in `docs/screenshots/` | how a screen looks: say which pictures are out of date |
| `docs/design.md`          | **Design decisions**: why things are as they are        | anything: read its section first, add a bullet for a choice someone might undo |

Everything for agents lives in `.ai/`:

- `.ai/guidelines/`: always-on context, loaded below.
- `.ai/skills/`: step-by-step workflows for recurring tasks. Use the
  matching one before you start.

Every change goes plan → user's OK → failing test → code → passing test →
handoff: see `.ai/guidelines/workflow.md`.

Agent-specific files (`CLAUDE.md`, `.claude/`, `.cursor/`, …) are
gitignored: link them to these locally. For Claude Code:
`ln -s AGENTS.md CLAUDE.md && mkdir -p .claude && ln -s ../.ai/skills .claude/skills`

| Skill               | Use when                                              |
| ------------------- | ----------------------------------------------------- |
| `add-source-type`   | adding a built-in source type (Linear, GitLab, …)      |
| `change-tui`        | keys, views, tabs, filters, popups, wording, colours   |
| `ship-change`       | finishing any change: verify, document, hand off       |

@.ai/guidelines/stack.md
@.ai/guidelines/architecture.md
@.ai/guidelines/conventions.md
@.ai/guidelines/security.md
@.ai/guidelines/workflow.md
