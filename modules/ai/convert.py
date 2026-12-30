"""Rewrites Claude Code markdown for other tools: convert.py <mode> <name> <in> <out>."""

import json
import sys
from pathlib import Path

import yaml


def split(text):
    if text.startswith("---\n") and "\n---" in text[3:]:
        head, body = text[4:].split("\n---", 1)
        return yaml.safe_load(head) or {}, body.partition("\n")[2].lstrip("\n")
    return {}, text


def with_frontmatter(meta, body):
    return (
        "---\n" + yaml.safe_dump(meta, sort_keys=False, width=10**6) + "---\n\n" + body
    )


def globs(meta):
    paths = meta.get("paths") or []
    return [paths] if isinstance(paths, str) else paths


def main(mode, name, source, out):
    meta, body = split(Path(source).read_text())
    described = {
        "name": meta.get("name", name),
        "description": meta.get("description", name),
    }
    out = Path(out)

    if mode == "codex-agent":
        fields = {**described, "developer_instructions": body}
        # A JSON string is also a valid TOML basic string.
        out.write_text("".join(f"{k} = {json.dumps(v)}\n" for k, v in fields.items()))
    elif mode == "codex-rule":
        scope = ", ".join(f"`{g}`" for g in globs(meta))
        out.write_text(
            (
                f"The next section applies only to files matching {scope}.\n\n"
                if scope
                else ""
            )
            + body
        )
    elif mode == "antigravity-agent":
        # `tools` and `model` hold Claude Code names; an unknown tool name can hang the subagent.
        out.write_text(with_frontmatter(described, body))
    elif mode == "antigravity-rule":
        trigger = (
            {"trigger": "glob", "globs": ", ".join(globs(meta))}
            if globs(meta)
            else {"trigger": "always_on"}
        )
        out.write_text(with_frontmatter(trigger, body))
    elif mode == "command-skill":
        out.mkdir()
        (out / "SKILL.md").write_text(with_frontmatter(described, body))
    else:
        sys.exit(f"convert.py: unknown mode {mode}")


if __name__ == "__main__":
    main(*sys.argv[1:])
