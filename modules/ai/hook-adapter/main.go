// Command hook-adapter runs a hook written for Claude Code inside another coding agent.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const usage = "usage: hook-adapter <codex|antigravity> <script>, with the tool's hook input on stdin"

func main() {
	os.Exit(adapt(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// adapt answers the tool on out and errOut, and returns the exit code. A failure of its own is 1,
// which neither tool takes for a verdict.
func adapt(args []string, in io.Reader, out, errOut io.Writer) int {
	code, err := dispatch(args, in, out, errOut)
	if err != nil {
		_, _ = fmt.Fprintln(errOut, "hook-adapter:", err)
		return 1
	}
	return code
}

func dispatch(args []string, in io.Reader, out, errOut io.Writer) (int, error) {
	if len(args) != 2 {
		return 0, errors.New(usage)
	}
	input, err := io.ReadAll(in)
	if err != nil {
		return 0, err
	}
	switch args[0] {
	case "codex":
		return codex(args[1], input, out, errOut)
	case "antigravity":
		return antigravity(args[1], input, out, errOut)
	}
	return 0, errors.New(usage)
}

// hookOutput is the part of a Claude Code hook's answer the other tools have a place for.
type hookOutput struct {
	EventName string `json:"hookEventName,omitempty"`
	Decision  string `json:"permissionDecision,omitempty"`
	Reason    string `json:"permissionDecisionReason,omitempty"`
	Context   string `json:"additionalContext,omitempty"`
}

type result struct {
	code           int
	stdout, stderr []byte
	answer         hookOutput
	isJSON         bool
}

// run gives input to the script, in dir when that exists.
func run(script string, input []byte, dir string) (result, error) {
	cmd := exec.Command("bash", script)
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		cmd.Dir = dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(input), &stdout, &stderr
	err := cmd.Run()
	if exit := (*exec.ExitError)(nil); err != nil && !errors.As(err, &exit) {
		return result{}, err
	}
	res := result{code: cmd.ProcessState.ExitCode(), stdout: stdout.Bytes(), stderr: stderr.Bytes()}
	var answer struct {
		Hook hookOutput `json:"hookSpecificOutput"`
	}
	if json.Unmarshal(res.stdout, &answer) == nil {
		res.answer, res.isJSON = answer.Hook, true
	}
	return res, nil
}

func (r result) feedback() string { return strings.TrimSpace(string(r.stderr)) }

// verdict is a PreToolUse hook's decision (allow, ask, deny or none) and the reason for it.
func (r result) verdict() (decision, reason string) {
	if r.code == 2 {
		return "deny", r.feedback()
	}
	return r.answer.Decision, r.answer.Reason
}

// absolute never leaves a path relative, since a hook that guards `*/dir/*` would miss it.
func absolute(dir, path string) (string, error) {
	if filepath.IsAbs(path) {
		return path, nil
	}
	return filepath.Abs(filepath.Join(dir, path))
}
