#!/bin/bash -e
# shellcheck source-path=SCRIPTDIR

# Tests what modules/applications/{codex,antigravity-cli} make of the `ai.*` options, and that
# modules/ai/hook-adapter.py runs a Claude Code hook for both. Run it as `/bin/bash -e tests/ai.sh`.
. "$(dirname "$0")/lib.sh"

work=$(mktemp -d)
sandboxes+=("$work")
trap remove_sandboxes EXIT

echo "nix: codex and antigravity-cli (tests/hosts.nix)"
ai="(import $tests_dir/hosts.nix { flake = builtins.getFlake \"git+file://$framework_dir\"; }).ai"
nix eval --json --impure --expr "removeAttrs $ai [\"files\"]" >"$work/values.json" &
values_pid=$!
files=$(nix build --no-link --print-out-paths --impure --expr "$ai.files")
wait "$values_pid"

# q <jq filter>: true when the filter holds for the evaluated host.
function q() { jq -e "$1" "$work/values.json" >/dev/null; }
check "neither tool turns Claude Code on" q '.claudeOff'
check "codex reviews requests to leave the sandbox" \
	q '.codexSettings | .approvals_reviewer == "auto_review" and .sandbox_mode == "workspace-write"'
check "codex falls back to CLAUDE.md" q '.codexSettings.project_doc_fallback_filenames == ["CLAUDE.md"]'
check "a codex plugin keeps the name it was given" q '.codexPlugins == ["named"]'
check "antigravity runs in auto mode" q '.antigravitySettings.settings.agentMode == "auto"'
check "codex allows and forbids command prefixes" \
	q '.codexRules | contains("[\"foo\",\"bar\"], decision = \"allow\"") and contains("[\"rm\",\"-rf\"], decision = \"forbidden\"")'
check "antigravity allows and denies command prefixes" \
	q '.antigravitySettings.permissions | (.allow | index("command(foo bar)")) != null and .deny == ["command(rm -rf)"]'
check "rules that are not a command prefix are left out" \
	q '(.codexRules + (.antigravitySettings.permissions | tostring)) | test("exact|tmp|;") | not'

check "AGENTS.md has the context" has "$files/AGENTS.md" CONTEXT-MARK
check "AGENTS.md has the tools" has "$files/AGENTS.md" "# Tools on this machine"
check "AGENTS.md says which files a rule is for" has "$files/AGENTS.md" 'only to files matching `**/*.go`'
check "a rule with paths becomes a glob rule" has "$files/go-style.md" "globs: '**/*.go, **/go.mod'"
check "a rule without paths is always on" has "$files/code-comments.md" "trigger: always_on"
check "a codex agent has its instructions" has "$files/agent.toml" 'developer_instructions = "'
check "an antigravity agent has no Claude Code tool names" lacks "$files/agent.md" "tools:"
check "a command becomes a skill" has "$files/greet/SKILL.md" "name: greet"
check "codex hooks are managed" has "$files/requirements.toml" "[[hooks.PreToolUse]]"
check "a disabled hook is left out" lacks "$files/requirements.toml" "hooks.Stop"
check "an event a tool lacks is left out" lacks "$files/hooks.json" "Notification"
check "antigravity matches its own tool names" has "$files/hooks.json" "edit_file|"

echo "hook-adapter.py"
cat >"$work/hook" <<'HOOK'
input=$(cat)
path=$(jq -r '.tool_input.file_path // empty' <<<"$input")
jq -r '"\(.tool_name) \(.tool_input.file_path // .tool_input.command)"' <<<"$input" >>"$LOG"
pwd -P >"$LOG.cwd"
case "$path" in
*ask*) echo '{"hookSpecificOutput":{"permissionDecision":"ask","permissionDecisionReason":"why"}}' ;;
*bad*) echo "bad file" >&2; exit 2 ;;
esac
HOOK
export LOG="$work/log"
# adapt <tool> <json>: runs the hook as that tool would; sets `code`, writes $work/out and $work/err.
function adapt() {
	: >"$LOG"
	code=0
	python3 "$framework_dir/modules/ai/hook-adapter.py" "$1" "$work/hook" <<<"$2" >"$work/out" 2>"$work/err" || code=$?
}
# patch <event> <file...>: the input Codex gives a hook for a patch that adds these files.
function patch() {
	local event=$1 text="*** Begin Patch"
	shift
	for f in "$@"; do text+=$'\n'"*** Add File: $f"$'\n+x'; done
	jq -cn --arg e "$event" --arg p "$text" --arg cwd "$work" \
		'{hook_event_name: $e, cwd: $cwd, tool_name: "apply_patch", tool_input: {command: $p}}'
}
# answers <jq filter>: true when the filter holds for the adapter's answer.
function answers() { jq -e "$1" "$work/out" >/dev/null; }
# call <event> <tool> <args json>: the input Antigravity gives a hook.
function call() {
	jq -cn --arg e "$1" --arg n "$2" --argjson a "$3" --arg cwd "$work" \
		'{hookEventName: $e, cwd: $cwd, toolCall: {name: $n, args: $a}}'
}

adapt codex "$(patch PreToolUse a.txt b.txt)"
check "codex: runs once per patched file" test "$(cat "$LOG")" = "Edit $work/a.txt
Edit $work/b.txt"
check "codex: says nothing when the hook allows" test "$code:$(cat "$work/out")" = "0:"
adapt codex "$(patch PreToolUse a.txt ask.txt)"
check "codex: ask becomes deny, with the reason" \
	answers '.hookSpecificOutput | .permissionDecision == "deny" and (.permissionDecisionReason | startswith("why"))'
adapt codex "$(patch PostToolUse a.txt bad.txt)"
check "codex: feedback after an edit exits 2" test "$code:$(cat "$work/err")" = "2:bad file"
adapt codex '{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls"}}'
check "codex: other tools pass through" has "$LOG" "Bash ls"

adapt antigravity "$(call PreToolUse write_file '{"Path":"ask.txt"}')"
check "antigravity: ask stays ask" answers '. == {decision: "ask", reason: "why"}'
check "antigravity: runs in the workspace" test "$(cat "$LOG.cwd")" = "$(cd "$work" && pwd -P)"
adapt antigravity "$(call PreToolUse edit_file '{"Path":"bad.txt"}')"
check "antigravity: exit 2 denies" answers '. == {decision: "deny", reason: "bad file"}'
adapt antigravity "$(call PreToolUse edit_file '{"Path":"a.txt"}')"
check "antigravity: no opinion is an empty answer" answers '. == {}'
adapt antigravity "$(call PostToolUse edit_file '{"Path":"bad.txt"}')"
check "antigravity: feedback after an edit reaches the model" answers '.overwriteResult | contains("bad file")'
adapt antigravity "$(call PreToolUse run_command '{"CommandLine":"ls"}')"
check "antigravity: shell commands read as Bash" has "$LOG" "Bash ls"

summary
