package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
)

const cannotAsk = "Codex hooks cannot ask, so this was blocked: show the user the change and let them make it."

var patchedFile = regexp.MustCompile(`(?m)^\*\*\* (?:Add File|Update File|Delete File|Move to): (.+?)\s*$`)

// Codex's hooks have Claude Code's form but for two things: an edit is one patch over any number of
// files, and an "ask" is reported as a failed hook and then ignored.
func codex(script string, input []byte, out, errOut io.Writer) (int, error) {
	var payload map[string]any
	if err := json.Unmarshal(input, &payload); err != nil {
		return 0, fmt.Errorf("input: %w", err)
	}
	cwd, _ := payload["cwd"].(string)
	before := payload["hook_event_name"] == "PreToolUse"

	if payload["tool_name"] != "apply_patch" {
		res, err := run(script, input, cwd)
		if err != nil {
			return 0, err
		}
		if decision, reason := res.verdict(); before && decision == "ask" {
			return 0, codexDeny(out, reason+" "+cannotAsk)
		}
		_, outFailed := out.Write(res.stdout)
		_, errFailed := errOut.Write(res.stderr)
		return res.code, errors.Join(outFailed, errFailed)
	}

	var feedback []string
	for _, path := range patchedFiles(payload) {
		path, err := absolute(cwd, path)
		if err != nil {
			return 0, err
		}
		call := maps.Clone(payload)
		call["tool_name"] = "Edit"
		call["tool_input"] = map[string]any{"file_path": path}
		input, err := json.Marshal(call)
		if err != nil {
			return 0, err
		}
		res, err := run(script, input, cwd)
		if err != nil {
			return 0, err
		}
		if before {
			switch decision, reason := res.verdict(); decision {
			case "deny":
				return 0, codexDeny(out, reason)
			case "ask":
				return 0, codexDeny(out, reason+" "+cannotAsk)
			}
		}
		if res.code != 2 {
			if _, err := errOut.Write(res.stderr); err != nil {
				return 0, err
			}
		} else if !slices.Contains(feedback, res.feedback()) {
			feedback = append(feedback, res.feedback())
		}
	}
	if len(feedback) > 0 {
		_, err := fmt.Fprintln(errOut, strings.Join(feedback, "\n"))
		return 2, err
	}
	return 0, nil
}

func patchedFiles(payload map[string]any) []string {
	input, _ := payload["tool_input"].(map[string]any)
	patch, _ := input["command"].(string)
	var paths []string
	for _, m := range patchedFile.FindAllStringSubmatch(patch, -1) {
		if !slices.Contains(paths, m[1]) {
			paths = append(paths, m[1])
		}
	}
	return paths
}

func codexDeny(out io.Writer, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "Blocked by a hook."
	}
	return json.NewEncoder(out).Encode(map[string]hookOutput{
		"hookSpecificOutput": {EventName: "PreToolUse", Decision: "deny", Reason: reason},
	})
}
