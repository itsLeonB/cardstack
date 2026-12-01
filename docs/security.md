# Hooks, permissions and security

The Pi extensions in `.pi/extensions/` enforce the rules below. Pi does not ask for approval before a tool call, so these extensions enforce the rules, not a settings allowlist.

## Enforced settings

- **`.pi/extensions/block-commit-on-main.ts`**: refuses `git commit` and `git merge` while the session is on `main`.
- **`.pi/extensions/deny-big-output.ts`**: refuses `cat` or `git diff` output over 20 KB, and a `read` over 40 KB without `offset` or `limit`. The message names the cheaper route (`--stat`, `offset`/`limit`, `ctx_execute_file`). Prefix a bash command with `BIG_OK=1 ` to override; change thresholds with `DENY_BIG_BASH_MAX` and `DENY_BIG_READ_MAX` (bytes).

A tool an agent can reach, it can run. Project trust gates `.pi/settings.json`, `.pi/mcp.json`, `.pi/extensions/` and project `.agents/skills/`: grant it per folder with `/trust`, which is why a fresh checkout asks before loading them.

## Secrets

Keep secrets in gitignored environment files. Reference them as `${VAR}` in MCP configuration; keep real values out of settings files and docs.
