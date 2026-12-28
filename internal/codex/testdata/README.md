# Recorded Output

These files are real output of Codex CLI 0.180.0, run against a server on the
same machine that gave made-up answers, with a made-up ChatGPT login or none. No
model was asked and no account was used.

- `*.jsonl` is what `codex exec --json` printed.
- `rate-limits.json`, `no-login.json` and `api-key.json` are replies of
  `codex app-server` to `account/rateLimits/read`.
- `no-login.stderr` is what `codex exec` printed without a login.

What OpenAI's servers really send is unconfirmed: no live answer was recorded.
