# antigravity-cli

Google's Antigravity CLI, `agy`, set up from the same [`ai.*` options](../../ai/README.md) as Claude
Code. This is the terminal tool, not the Antigravity desktop app.

```nix
applications.antigravity-cli.enable = true;
applications.antigravity-cli.package = pkgs.llm-agents.antigravity-cli;   # optional: newer than nixpkgs
```

Run `agy` and sign in once. `/mcp` signs in to the remote MCP servers.

## What maps where

| Option                                 | Becomes                                                                                   |
| -------------------------------------- | ----------------------------------------------------------------------------------------- |
| `ai.context`                           | `~/.gemini/AGENTS.md`                                                                     |
| `ai.rules`, `ai.tools`                 | `~/.gemini/config/rules/<name>.md`; `paths:` becomes a `glob` trigger                     |
| `ai.skills`, `ai.commands`             | `~/.gemini/antigravity-cli/skills/<name>/`                                                |
| `ai.agents`                            | `~/.gemini/config/agents/<name>.md`, without Claude Code's `tools` and `model`            |
| `ai.mcpServers`                        | `~/.gemini/config/mcp_config.json`                                                        |
| `ai.permissions`                       | `permissions` in `settings.json`; only `Bash(<words>:*)` rules have an equivalent         |
| `ai.hooks`                             | `~/.gemini/config/hooks.json`, for `PreToolUse`, `PostToolUse`, `SessionStart` and `Stop` |
| `applications.antigravity-cli.plugins` | `~/.gemini/config/plugins/<name>/`                                                        |
| `ai.lspServers`, `ai.plugins`          | nothing: there is no LSP setting, and `ai.plugins` holds Claude Code plugins              |

## Settings

`~/.gemini/antigravity-cli/settings.json` stays a writable file. Each switch merges
`applications.antigravity-cli.settings` into it, and those values win. The permission lists are
replaced whole, so an "always allow" you gave in the app is lost at the next switch; add lasting ones to
`ai.permissions`. A setting or MCP server removed from Nix stays in the file until you delete it.

`agentMode` defaults to `auto`, as Claude Code's does.

[`hook-adapter.py`](../../ai/hook-adapter.py) lets the hooks stay written for Claude Code.
