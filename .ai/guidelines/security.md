# Security and trust boundaries

Everything from a source (API JSON, a command's stdout, an AI's answer, an
email) is **untrusted data**.

- **Clean outside text** before storing or showing it: `refresh.Run` calls
  `model.CleanItem`; text shown from elsewhere (details, threads, errors from
  programs) goes through `model.Clean`. No terminal escapes reach the screen.
- **`o` opens only `http(s)` URLs.** A non-http link from an AI is dropped,
  the item kept.
- **Values that go into a query or prompt are validated by regexp first**:
  GitHub org names (`githubName`), Bitbucket workspaces, repos and user ids
  (`bitbucketName`, `bitbucketUser`), pull request ids (`pullID`).
- **Secrets never touch `config.toml`**: `Secret` fields go to the OS keyring
  as `<name>.<key>` (service `docket`, or `docket/<profile>`), overridable
  by `$DOCKET_<NAME>_<KEY>` (in a profile only by
  `$DOCKET_<PROFILE>__<NAME>_<KEY>`). Never log a token. `config.toml` is written with mode 0600; state dirs 0700.
- **The Google sign-in** (`sources/oauth.go`): listens on 127.0.0.1 only and
  until one answer with the right `state`; PKCE; access tokens stay in memory;
  the refresh token is a `Hidden` secret, in the keyring only. Its tokens go
  only to `imap.gmail.com`. No code, token or client secret in logs or errors.
- **Mail text headed for a reply** is cleaned too: header values are put on
  one line, addresses with odd characters dropped. The reply's temporary file
  is 0600 and removed once saved.
- **Command sources** run without a shell (`proc.SplitCommandLine`), with a time
  limit. Item ids go to them only through `program.runFor`: one argument,
  refused if it could be taken for a flag.
- **Agents working here**: never read `.env*`, keyring entries or the user's
  real `~/.config/docket/config.toml` / cache. Use `--demo` or `:memory:`.
