# Codex and Antigravity CLIs

**Why:** use Codex and Antigravity (`agy`) with the same setup as Claude Code. The packages come from
the `llm-agents` flake, because these tools change quickly.

**Not goals:** the desktop apps, language servers, and porting Claude Code plugins that do not
support these tools.

## Approaches

1. **One module per tool that reads `ai.*` and fills home-manager's modules** (chosen). Nothing
   changes for whoever contributes to `ai.*`, and home-manager keeps up with the file formats.
2. **Write the config files ourselves.** Full control, but we would track two fast-moving formats.
3. **Point both tools at `~/.claude`.** Little code, but their agents, hooks and permissions use
   other formats.

## Decisions

- Content stays in Claude Code's format and is converted at build time. Hooks run through an adapter.
- Settings files stay writable and are merged on each switch, since both tools write to them.
- Codex hooks go in `/etc/codex/requirements.toml`. Codex skips a user's own hooks until each is approved.
- A hook that asks blocks in Codex, which ignores an "ask" answer and runs the tool.
- Plugins are an option per tool, because `ai.plugins` holds Claude Code plugins.
- `AGENTS.md` is the instruction file in a repo, and `CLAUDE.md` imports it.
