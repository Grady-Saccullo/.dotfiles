package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The hook asks about a path with "ask" in it, rejects one with "bad", and logs what it was given.
const hook = `
input=$(cat)
printf '%s\n' "$input" >>"$LOG"
pwd -P >"$LOG.cwd"
case "$input" in
*ask*) echo '{"hookSpecificOutput":{"permissionDecision":"ask","permissionDecisionReason":"why"}}' ;;
*bad*) echo "bad file" >&2; exit 2 ;;
*crash*) echo "oops" >&2; exit 1 ;;
*greet-json*) echo '{"hookSpecificOutput":{"additionalContext":"hello"}}' ;;
*greet*) echo "hello" ;;
esac
`

type outcome struct {
	code        int
	out, errOut string
	calls       []call
	ranIn       string
}

type call struct {
	Event string `json:"hook_event_name"`
	Tool  string `json:"tool_name"`
	Input struct {
		FilePath string `json:"file_path"`
		Command  string `json:"command"`
	} `json:"tool_input"`
}

func adaptHook(t *testing.T, tool, script string, payload map[string]any) outcome {
	t.Helper()
	dir := t.TempDir()
	log, path := filepath.Join(dir, "log"), filepath.Join(dir, "hook")
	t.Setenv("LOG", log)
	if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	stdin, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut strings.Builder
	got := outcome{code: adapt([]string{tool, path}, strings.NewReader(string(stdin)), &out, &errOut)}
	got.out, got.errOut = strings.TrimSpace(out.String()), strings.TrimSpace(errOut.String())
	logged, _ := os.ReadFile(log)
	for line := range strings.Lines(string(logged)) {
		var c call
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			t.Fatalf("the hook got %q: %v", line, err)
		}
		got.calls = append(got.calls, c)
	}
	ranIn, _ := os.ReadFile(log + ".cwd")
	got.ranIn = strings.TrimSpace(string(ranIn))
	return got
}

func patch(event, cwd string, headers ...string) map[string]any {
	text := "*** Begin Patch\n"
	for _, h := range headers {
		text += "*** " + h + "\n+x\n"
	}
	return map[string]any{
		"hook_event_name": event, "cwd": cwd, "tool_name": "apply_patch",
		"tool_input": map[string]any{"command": text + "*** End Patch"},
	}
}

func TestCodexRunsAHookOncePerPatchedFile(t *testing.T) {
	got := adaptHook(t, "codex", hook, patch("PreToolUse", "/repo",
		"Add File: a.txt", "Update File: b.txt", "Move to: sub/c.txt", "Delete File: /abs/d.txt", "Update File: a.txt"))
	var paths []string
	for _, c := range got.calls {
		if c.Tool != "Edit" {
			t.Errorf("tool_name = %q, want Edit", c.Tool)
		}
		paths = append(paths, c.Input.FilePath)
	}
	if want := "/repo/a.txt /repo/b.txt /repo/sub/c.txt /abs/d.txt"; strings.Join(paths, " ") != want {
		t.Errorf("paths = %v, want %s", paths, want)
	}
	if got.code != 0 || got.out != "" {
		t.Errorf("got exit %d and %q, want a silent 0", got.code, got.out)
	}
}

func TestCodexAnswers(t *testing.T) {
	bash := func(event, command string) map[string]any {
		return map[string]any{
			"hook_event_name": event, "tool_name": "Bash", "tool_input": map[string]any{"command": command},
		}
	}
	tests := []struct {
		name    string
		payload map[string]any
		code    int
		reason  string // of a deny on stdout
		errOut  string
	}{
		{"ask about a patch blocks it", patch("PreToolUse", "/repo", "Add File: a", "Add File: ask"), 0, "why " + cannotAsk, ""},
		{"exit 2 on a patch blocks it", patch("PreToolUse", "/repo", "Add File: bad"), 0, "bad file", ""},
		{"feedback on every file comes back once", patch("PostToolUse", "/repo", "Add File: bad1", "Add File: ok", "Add File: bad2"), 2, "", "bad file"},
		{"a crashing hook blocks nothing", patch("PreToolUse", "/repo", "Add File: crash"), 0, "", "oops"},
		{"ask about a command blocks it", bash("PreToolUse", "ask"), 0, "why " + cannotAsk, ""},
		{"exit 2 on a command passes through", bash("PreToolUse", "bad"), 2, "", "bad file"},
		{"other commands pass through", bash("PreToolUse", "ls"), 0, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := adaptHook(t, "codex", hook, tt.payload)
			var answer struct {
				Hook hookOutput `json:"hookSpecificOutput"`
			}
			if got.out != "" {
				if err := json.Unmarshal([]byte(got.out), &answer); err != nil {
					t.Fatalf("stdout %q: %v", got.out, err)
				}
				if answer.Hook.EventName != "PreToolUse" || answer.Hook.Decision != "deny" {
					t.Errorf("answer = %s, want a PreToolUse deny", got.out)
				}
			}
			if got.code != tt.code || answer.Hook.Reason != tt.reason || got.errOut != tt.errOut {
				t.Errorf("got exit %d, reason %q, stderr %q", got.code, answer.Hook.Reason, got.errOut)
			}
		})
	}
}

func TestCodexPassesOtherInputOnUntouched(t *testing.T) {
	got := adaptHook(t, "codex", `cat`, map[string]any{"hook_event_name": "Stop", "turn_id": 12345678901234567})
	if want := `{"hook_event_name":"Stop","turn_id":12345678901234567}`; got.out != want {
		t.Errorf("the hook got %s, want %s", got.out, want)
	}
}

func TestAntigravityAnswers(t *testing.T) {
	use := func(event, tool string, args map[string]any) map[string]any {
		return map[string]any{
			"hookEventName": event, "cwd": "/repo", "toolCall": map[string]any{"name": tool, "args": args},
		}
	}
	path := func(p string) map[string]any { return map[string]any{"Path": p} }
	tests := []struct {
		name    string
		payload map[string]any
		tool    string // what the hook was told
		on      string // its file_path or command
		want    string // on stdout
	}{
		{"ask", use("PreToolUse", "write_file", path("ask")), "Write", "/repo/ask", `{"decision":"ask","reason":"why"}`},
		{"exit 2 denies", use("PreToolUse", "edit_file", path("bad")), "Edit", "/repo/bad", `{"decision":"deny","reason":"bad file"}`},
		{"no opinion", use("PreToolUse", "read_file", path("/abs/a")), "Read", "/abs/a", `{}`},
		{"a crashing hook blocks nothing", use("PreToolUse", "edit_file", path("crash")), "Edit", "/repo/crash", `{}`},
		{"older path argument", use("PreToolUse", "write_to_file", map[string]any{"TargetFile": "a"}), "Write", "/repo/a", `{}`},
		{"a command", use("PreToolUse", "run_command", map[string]any{"CommandLine": "ls"}), "Bash", "ls", `{}`},
		{"a tool with no Claude Code name", use("PreToolUse", "browse", path("a")), "browse", "/repo/a", `{}`},
		{"feedback", use("PostToolUse", "edit_file", path("bad")), "Edit", "/repo/bad", `{"overwriteResult":"The tool ran, but a hook reported a problem:\nbad file"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := adaptHook(t, "antigravity", hook, tt.payload)
			if len(got.calls) != 1 {
				t.Fatalf("the hook ran %d times, want 1", len(got.calls))
			}
			c := got.calls[0]
			if c.Tool != tt.tool || c.Input.FilePath+c.Input.Command != tt.on {
				t.Errorf("the hook got %+v, want %s on %s", c, tt.tool, tt.on)
			}
			if got.code != 0 || got.out != tt.want {
				t.Errorf("got exit %d and %s, want 0 and %s", got.code, got.out, tt.want)
			}
		})
	}
}

func TestAntigravitySessionStart(t *testing.T) {
	want := `{"injectSteps":[{"systemMessage":{"systemMessage":"hello"}}]}`
	for _, id := range []string{"greet", "greet-json"} {
		got := adaptHook(t, "antigravity", hook, map[string]any{"hookEventName": "SessionStart", "conversationId": id})
		if got.out != want {
			t.Errorf("%s: got %s, want %s", id, got.out, want)
		}
	}
}

func TestAntigravitySessionStartWithoutContext(t *testing.T) {
	got := adaptHook(t, "antigravity", `echo '{"continue":true}'`, map[string]any{"hookEventName": "SessionStart"})
	if got.out != `{}` {
		t.Errorf("got %s, want {}", got.out)
	}
}

func TestADenyAlwaysHasAReason(t *testing.T) {
	got := adaptHook(t, "codex", `exit 2`, patch("PreToolUse", "/repo", "Add File: a"))
	if !strings.Contains(got.out, `"permissionDecisionReason":"Blocked by a hook."`) {
		t.Errorf("got %s, want a reason", got.out)
	}
}

func TestHooksRunInTheWorkspace(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, payload := range map[string]map[string]any{
		"codex":       patch("PreToolUse", dir, "Add File: a"),
		"antigravity": {"hookEventName": "Stop", "workspacePaths": []string{dir}},
	} {
		if got := adaptHook(t, name, hook, payload); got.ranIn != dir {
			t.Errorf("%s: the hook ran in %s, want %s", name, got.ranIn, dir)
		}
	}
}

func TestAPathIsAbsoluteWithoutAWorkingDirectory(t *testing.T) {
	for name, payload := range map[string]map[string]any{
		"codex": patch("PreToolUse", "", "Add File: a"),
		"antigravity": {
			"hookEventName": "PreToolUse",
			"toolCall":      map[string]any{"name": "edit_file", "args": map[string]any{"Path": "a"}},
		},
	} {
		got := adaptHook(t, name, hook, payload)
		if len(got.calls) != 1 || !filepath.IsAbs(got.calls[0].Input.FilePath) {
			t.Errorf("%s: the hook got %+v, want one absolute path", name, got.calls)
		}
	}
}

func TestBadUse(t *testing.T) {
	for name, args := range map[string][]string{"no script": {"codex"}, "unknown tool": {"other", "x"}} {
		var out, errOut strings.Builder
		if code := adapt(args, strings.NewReader("{}"), &out, &errOut); code != 1 || errOut.String() == "" {
			t.Errorf("%s: exit %d, stderr %q", name, code, errOut.String())
		}
	}
	var out, errOut strings.Builder
	if code := adapt([]string{"codex", "x"}, strings.NewReader("not json"), &out, &errOut); code != 1 {
		t.Errorf("bad input: exit %d, want 1", code)
	}
}
