"""Runs a Claude Code hook for another tool: hook-adapter.py <codex|antigravity> <script>.

Translates the tool's stdin into Claude Code's, and the hook's answer back.
"""

import json
import os
import re
import subprocess
import sys

ANTIGRAVITY_TOOLS = {
    "run_command": "Bash",
    "read_file": "Read",
    "write_file": "Write",
    "write_to_file": "Write",
    "edit_file": "Edit",
    "replace_file_content": "Edit",
    "multi_replace_file_content": "Edit",
}
PATCH_FILE = re.compile(
    r"^\*\*\* (?:Add File|Update File|Delete File|Move to): (.+?)\s*$", re.MULTILINE
)


def run(script, payload):
    cwd = payload.get("cwd")
    done = subprocess.run(
        ["bash", script],
        input=json.dumps(payload),
        capture_output=True,
        text=True,
        check=False,
        cwd=cwd if cwd and os.path.isdir(cwd) else None,
    )
    try:
        answer = json.loads(done.stdout)
    except ValueError:
        answer = None
    return done, answer if isinstance(answer, dict) else {}


def decision(done, answer):
    """The hook's PreToolUse verdict as (allow|ask|deny|None, reason)."""
    if done.returncode == 2:
        return "deny", done.stderr.strip()
    specific = answer.get("hookSpecificOutput") or {}
    return specific.get("permissionDecision"), specific.get(
        "permissionDecisionReason"
    ) or ""


def finish(done):
    sys.stdout.write(done.stdout)
    sys.stderr.write(done.stderr)
    return done.returncode


def codex(script, payload):
    if payload.get("tool_name") != "apply_patch":
        done, answer = run(script, payload)
        if (
            payload.get("hook_event_name") == "PreToolUse"
            and decision(done, answer)[0] == "ask"
        ):
            return codex_deny(decision(done, answer)[1])
        return finish(done)

    # One patch can touch several files; Claude Code hooks expect one `file_path` per call.
    cwd = payload.get("cwd") or os.getcwd()
    patch = (payload.get("tool_input") or {}).get("command") or ""
    feedback = []
    for path in dict.fromkeys(PATCH_FILE.findall(patch)):
        call = {
            **payload,
            "tool_name": "Edit",
            "tool_input": {"file_path": os.path.join(cwd, path)},
        }
        done, answer = run(script, call)
        if payload.get("hook_event_name") == "PreToolUse":
            verdict, reason = decision(done, answer)
            if verdict in ("ask", "deny"):
                return codex_deny(reason, verdict)
        if done.returncode == 2:
            feedback.append(done.stderr.strip())
        elif done.stderr:
            sys.stderr.write(done.stderr)
    if feedback:
        print("\n".join(dict.fromkeys(feedback)), file=sys.stderr)
        return 2
    return 0


def codex_deny(reason, verdict="ask"):
    # Codex has no "ask" answer: it ignores one and runs the tool.
    if verdict == "ask":
        reason += " Codex hooks cannot ask, so this was blocked: show the user the change and let them make it."
    print(
        json.dumps(
            {
                "hookSpecificOutput": {
                    "hookEventName": "PreToolUse",
                    "permissionDecision": "deny",
                    "permissionDecisionReason": reason.strip() or "Blocked by a hook.",
                }
            }
        )
    )
    return 0


def antigravity(script, payload):
    event = payload.get("hookEventName")
    cwd = (
        payload.get("cwd")
        or next(iter(payload.get("workspacePaths") or []), None)
        or os.getcwd()
    )
    call = payload.get("toolCall") or {}
    args = call.get("args") or {}
    tool_input = dict(args)
    if "CommandLine" in args:
        tool_input["command"] = args["CommandLine"]
    path = args.get("Path") or args.get("TargetFile") or args.get("AbsolutePath")
    if path:
        tool_input["file_path"] = os.path.join(cwd, path)

    done, answer = run(
        script,
        {
            "session_id": payload.get("conversationId"),
            "transcript_path": payload.get("transcriptPath"),
            "cwd": cwd,
            "hook_event_name": event,
            "tool_name": ANTIGRAVITY_TOOLS.get(call.get("name"), call.get("name")),
            "tool_input": tool_input,
        },
    )
    sys.stderr.write(done.stderr)

    result = {}
    if event == "PreToolUse":
        verdict, reason = decision(done, answer)
        if verdict in ("allow", "ask", "deny"):
            result = {"decision": verdict, "reason": reason}
    elif event == "PostToolUse" and done.returncode == 2:
        result = {
            "overwriteResult": f"The tool ran, but a hook reported a problem:\n{done.stderr.strip()}"
        }
    elif event == "SessionStart":
        context = (answer.get("hookSpecificOutput") or {}).get("additionalContext")
        context = context or ("" if answer else done.stdout.strip())
        if context:
            result = {"injectSteps": [{"systemMessage": {"systemMessage": context}}]}
    print(json.dumps(result))
    return 0


if __name__ == "__main__":
    tool, hook = sys.argv[1:]
    sys.exit(
        {"codex": codex, "antigravity": antigravity}[tool](hook, json.load(sys.stdin))
    )
