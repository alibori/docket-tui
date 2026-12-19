# docket — agent instructions

docket is a terminal planner in Go: issues, code reviews and mail from
configured sources (Jira, GitHub, IMAP mail, any JSON command), shown by day, week and month. `README.md` is the user manual and
holds the **Design decisions**: read the ones that touch your change.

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
| `change-claude-run` | the `docket-claude-mail` add-on: prompts, tools, guard |
| `ship-change`       | finishing any change: verify, document, hand off       |

@.ai/guidelines/stack.md
@.ai/guidelines/architecture.md
@.ai/guidelines/conventions.md
@.ai/guidelines/security.md
@.ai/guidelines/workflow.md
