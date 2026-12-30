# codex

OpenAI's Codex CLI, set up from the same [`ai.*` options](../../ai/README.md) as Claude Code.

```nix
applications.codex.enable = true;
applications.codex.package = pkgs.llm-agents.codex;   # optional: newer than nixpkgs
```

Run `codex` and sign in once. `/mcp` signs in to the remote MCP servers.

## What maps where

| Option                               | Becomes                                                                       |
| ------------------------------------ | ----------------------------------------------------------------------------- |
| `ai.context`, `ai.tools`, `ai.rules` | one `~/.codex/AGENTS.md`; a rule with `paths:` says which files it is for     |
| `ai.skills`, `ai.commands`           | `~/.codex/skills/<name>/`                                                     |
| `ai.agents`                          | `~/.codex/agents/<name>.toml`, without Claude Code's `tools` and `model`      |
| `ai.mcpServers`                      | `mcp_servers` in `config.toml`                                                |
| `ai.permissions`                     | `~/.codex/rules/ai.rules`; only `Bash(<words>:*)` rules have an equivalent    |
| `ai.hooks`                           | `/etc/codex/requirements.toml`                                                |
| `applications.codex.plugins`         | installed and turned on as Codex plugins                                      |
| `ai.lspServers`, `ai.plugins`        | nothing: Codex has no LSP setting, and `ai.plugins` holds Claude Code plugins |

## Settings

`~/.codex/config.toml` stays a writable file. Each switch merges `applications.codex.settings` into
it, and those values win. A setting or MCP server removed from Nix stays in the file until you delete it.

The defaults match Claude Code's auto mode: Codex works in the workspace sandbox, and a second model
reviews each request to leave it (`approvals_reviewer = "auto_review"`). A command that
`ai.permissions.allow` lists runs outside the sandbox with no review.

`CLAUDE.md` is a fallback name, so a repo without an `AGENTS.md` still has its instructions read.

## Hooks

Codex ignores a user's own hooks until each is approved in `/hooks`, and again after every change.
Hooks in `/etc/codex/requirements.toml` count as managed policy and run at once, for every user of the
machine. Linux without NixOS has no root step, so there they go in
`~/.codex/hooks.json` and need that approval.

[`hook-adapter.py`](../../ai/hook-adapter.py) lets the hooks stay written for Claude Code. It runs
them once per file in a patch. Codex has no "ask" answer, so a hook that asks blocks the edit instead.
Plugin hooks are not managed: approve them in `/hooks`.
