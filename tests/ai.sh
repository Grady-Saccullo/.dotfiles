#!/bin/bash -e
# shellcheck source-path=SCRIPTDIR

# Tests what modules/applications/{codex,antigravity-cli} make of the `ai.*` options, hooks included.
# Run it as `/bin/bash -e tests/ai.sh`.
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
check "codex gets a local MCP server without Claude Code's alwaysLoad" \
	q '.codexSettings.mcp_servers.local == {command: "/bin/x", args: ["serve"]}'
check "codex gets a remote MCP server's headers under its own name" \
	q '.codexSettings.mcp_servers.remote == {url: "https://example.com/mcp", http_headers: {"X-Test": "1"}}'
check "codex starts a server with a file-backed env through a wrapper" \
	q '.codexSettings.mcp_servers.fileEnv | keys == ["command"] and (.command | endswith("mcp-fileEnv-wrapper"))'
check "Claude Code still gets alwaysLoad" q '.mcpRegistry.local.alwaysLoad'
check "antigravity runs in auto mode" q '.antigravitySettings.settings.agentMode == "auto"'
check "codex allows and forbids command prefixes" \
	q '.codexRules | contains("[\"foo\",\"bar\"], decision = \"allow\"") and contains("[\"rm\",\"-rf\"], decision = \"forbidden\"")'
check "antigravity allows and denies command prefixes" \
	q '.antigravitySettings.permissions | (.allow | index("command(foo bar)")) != null and .deny == ["command(rm -rf)"]'
check "rules that are not a command prefix are left out" \
	q '(.codexRules + (.antigravitySettings.permissions | tostring)) | test("exact|tmp|;") | not'

check "AGENTS.md has the context" has "$files/AGENTS.md" CONTEXT-MARK
check "AGENTS.md has the tools" has "$files/AGENTS.md" "# Tools on this machine"
check "AGENTS.md has the rules" has "$files/AGENTS.md" "# Code comments"
check "both tools get the same instructions" cmp -s "$files/AGENTS.md" "$files/gemini-AGENTS.md"
check "codex hooks are managed" has "$files/requirements.toml" "[[hooks.PreToolUse]]"
check "a disabled hook is left out" lacks "$files/requirements.toml" "hooks.Stop"
check "an event a tool lacks is left out" lacks "$files/hooks.json" "Notification"
check "antigravity matches its own tool names" has "$files/hooks.json" "edit_file|"

echo "the framework's hooks, run as each tool's config says"
toml="builtins.fromTOML (builtins.unsafeDiscardStringContext (builtins.readFile \"$files/requirements.toml\"))"
nix eval --json --impure --expr "($toml).hooks" >"$work/codex.json"
jq .dotfiles "$files/hooks.json" >"$work/antigravity.json"
echo 'a: [' >"$work/bad.yaml"
# hook <codex|antigravity> <event> <hook name> <input>: sets `code`, writes $work/out and $work/err.
function hook() {
	local command
	command=$(jq -r --arg e "$2" --arg n "$3" \
		'.[$e][].hooks[].command | select(contains($n))' "$work/$1.json")
	code=0
	bash -c "$command" <<<"$4" >"$work/out" 2>"$work/err" || code=$?
}
# answers <jq filter>: true when the filter holds for the hook's answer.
function answers() { jq -e "$1" "$work/out" >/dev/null; }
# patch <event> <file>: the input Codex gives a hook for a patch to this file.
function patch() {
	jq -cn --arg e "$1" --arg f "$2" --arg cwd "$work" '{hook_event_name: $e, cwd: $cwd,
		tool_name: "apply_patch", tool_input: {command: "*** Begin Patch\n*** Update File: \($f)\n+x\n*** End Patch"}}'
}
# write <event> <file>: the input Antigravity gives a hook for a write to this file.
function write() {
	jq -cn --arg e "$1" --arg f "$2" --arg cwd "$work" \
		'{hookEventName: $e, cwd: $cwd, toolCall: {name: "write_file", args: {Path: $f}}}'
}

adapter=$(nix build --no-link --print-out-paths "git+file://$framework_dir#hook-adapter")
check "hosts run the flake's own hook-adapter package" has "$files/requirements.toml" "$adapter/bin/hook-adapter"
hook codex PreToolUse protect-ci-workflows "$(patch PreToolUse .github/workflows/ci.yml)"
check "codex blocks an edit to a CI workflow" answers '.hookSpecificOutput.permissionDecision == "deny"'
hook codex PreToolUse protect-ci-workflows "$(patch PreToolUse a.txt)"
check "codex lets other edits through" test "$code:$(cat "$work/out")" = "0:"
hook codex PostToolUse validate-yaml "$(patch PostToolUse bad.yaml)"
check "codex hears about broken YAML" test "$code:$(head -1 "$work/err")" = "2:YAML syntax error in $work/bad.yaml:"
hook antigravity PreToolUse protect-ci-workflows "$(write PreToolUse .github/workflows/ci.yml)"
check "antigravity asks about a CI workflow" answers '.decision == "ask"'
hook antigravity PostToolUse validate-yaml "$(write PostToolUse bad.yaml)"
check "antigravity hears about broken YAML" answers '.overwriteResult | contains("YAML syntax error")'

summary
