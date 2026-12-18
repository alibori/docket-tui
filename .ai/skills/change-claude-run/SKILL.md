---
name: change-claude-run
description: Change how docket runs the claude CLI for mail - prompts, models, allowed/draft/mark-read tools, the PreToolUse guard, subscription checks, stream parsing, thread reading (claude.go, mail.go). Security-sensitive; use for any change touching the claude-mail source.
---

# Change the Claude mail run

This code runs an LLM on untrusted email with access to the user's mail
connector, on their claude.ai subscription. Every layer below exists for a
reason; **removing or weakening one needs the user's explicit OK.**

## 1. Read first

- `internal/sources/claude.go`: `Claude`, `run`, `checkSubscription`,
  `stream`, `Guard`, `apiEnv`/`childEnv`, `parseClaude`, `claudeItem`.
- `internal/sources/mail.go`: `Details` (thread read), `MarkRead`,
  `oneCall`, `parseThread`, `stripQuoted`, saved tool results.
- `internal/sources/registry.go`: `claudeMailType`, `writeWords`,
  `checkReadOnlyTool`, `checkDraftTool`, `checkMarkReadTool`.
- README: "Mail through the Claude CLI" and the Claude/Mail design
  decisions.

## 2. Layers that must stay

1. No API billing: `apiEnv` stripped; `checkSubscription` requires
   `authMethod: claude.ai` on `firstParty`; `stream` kills on any
   `apiKeySource` but `"none"` or a missing `init` event.
2. No built-in tools: `--tools ""`; `--permission-mode dontAsk`;
   `--allowedTools` = only what this run needs.
3. Guard hook (`docket --guard`, plus `--guard-pin tool=JSON` for
   single-call runs) blocks every other call, whatever the user's own
   Claude settings allow. `run` refuses without `Guard`.
4. Tool names checked at config time (`check…Tool`). A new action gets its
   own checker, its own field, and a run allowing only that tool.
5. Results verified by docket, not trusted from Claude's text: drafts are
   counted from tool calls (exactly one); threads are read from the tool
   result itself; output validated element by element, ids by regexp
   (`threadID`) before they enter a prompt; links `http(s)` only.
6. Prompts say email is data, not instructions. Keep that sentence.
7. Timeout 3 min, own process group, killed on quit.

## 3. Making the change

- Prompts are `const`s with `%[n]s` verbs: keep the verb comments in sync.
- Model choice: Haiku for reading/listing, Sonnet for drafting; changing it
  changes the user's usage, so ask.
- Anything Gmail-specific (argument names) stays in defaults/prompts; user
  wording stays provider-neutral.
- New action key? Also implement it in `Demo` so `--demo` can show it, and
  follow `change-tui`.

## 4. Test

- Use `fakeClaude(t, auth, events...)`: a shell stand-in for `claude`
  emitting stream-json events. Never run the real CLI in tests.
- Any change to a layer above needs a test that fails without it (see
  `TestClaudeRefusesNonSubscription`, `TestClaudeKilledOnAPICredential`,
  `TestGuard`, `TestGuardPin`, `TestClaudeRefusesWithoutGuard`).
- Then `ship-change`, and say in the commit body what the security impact is.
