# Security and trust boundaries

Everything from a source (API JSON, a command's stdout, an AI's answer, an
email) is **untrusted data**.

- **Clean outside text** before storing or showing it: `refresh.Run` calls
  `model.CleanItem`; text shown from elsewhere (details, threads, errors from
  programs) goes through `model.Clean`. No terminal escapes reach the screen.
- **`o` opens only `http(s)` URLs.** A non-http link from an AI is dropped,
  the item kept.
- **Values that go into a query or prompt are validated by regexp first**:
  GitHub org names (`githubName`), Gmail thread ids (`threadID`).
- **Secrets never touch `config.toml`**: `Secret` fields go to the OS keyring
  as `<name>.<key>` (service `docket`, or `docket/<profile>`), overridable
  by `$DOCKET_<NAME>_<KEY>` (in a profile only by
  `$DOCKET_<PROFILE>__<NAME>_<KEY>`). Never log a token. `config.toml` is written with mode 0600; state dirs 0700.
- **The Google sign-in** (`sources/oauth.go`): listens on 127.0.0.1 only and
  until one answer with the right `state`; PKCE; access tokens stay in memory;
  the refresh token is a `Hidden` secret, in the keyring only. Its tokens go
  only to `imap.gmail.com`. No code, token or client secret in logs or errors.
- **Command sources** run without a shell (`proc.SplitCommandLine`), with a time
  limit. Item ids go to them only through `program.runFor`: one argument,
  refused if it could be taken for a flag.
- **The add-on's `claude` run is locked down** (see skill `change-claude-run`); its
  layers must all stay:
  1. `apiEnv` stripped from the child environment (`childEnv`).
  2. `checkSubscription`: only `claude.ai` auth on `firstParty`.
     Layers 1–3 are off only with the user's own `sign_in = "any"`.
  3. `stream` kills the run if `init.apiKeySource` isn't `"none"` or no
     `init` arrives.
  4. `--tools ""`, `--permission-mode dontAsk`, `--allowedTools` list.
  5. `PreToolUse` hook → `docket-claude-mail --guard` (`Guard`), with `--guard-pin` for
     single-call runs (mark read).
  6. Tool-name checks: `checkReadOnlyTool`, `checkDraftTool`,
     `checkMarkReadTool`.
  7. Own process group (`proc.OwnGroup`), killed whole on quit/timeout; docket stops the
     add-on with SIGTERM first (`proc.StopGently`) so that it can do this.
- **Agents working here**: never read `.env*`, keyring entries or the user's
  real `~/.config/docket/config.toml` / cache. Use `--demo` or `:memory:`.
