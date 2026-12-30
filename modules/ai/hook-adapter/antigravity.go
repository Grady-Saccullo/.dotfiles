package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"strings"
)

// Antigravity's tools by the Claude Code name a hook knows them under. Nix reads it for the matchers.
//
//go:embed antigravity-tools.json
var antigravityToolsJSON []byte

type antigravityInput struct {
	Event          string   `json:"hookEventName"`
	Session        string   `json:"conversationId"`
	Transcript     string   `json:"transcriptPath"`
	Cwd            string   `json:"cwd"`
	WorkspacePaths []string `json:"workspacePaths"`
	ToolCall       struct {
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"toolCall"`
}

type claudeInput struct {
	Session    string         `json:"session_id"`
	Transcript string         `json:"transcript_path"`
	Cwd        string         `json:"cwd"`
	Event      string         `json:"hook_event_name"`
	Tool       string         `json:"tool_name,omitempty"`
	ToolInput  map[string]any `json:"tool_input,omitempty"`
}

type antigravityAnswer struct {
	Decision        string `json:"decision,omitempty"`
	Reason          string `json:"reason,omitempty"`
	OverwriteResult string `json:"overwriteResult,omitempty"`
	InjectSteps     []step `json:"injectSteps,omitempty"`
}

type step struct {
	Message struct {
		Text string `json:"systemMessage"`
	} `json:"systemMessage"`
}

// Antigravity has a format of its own both ways, and takes any exit code but 0 for a broken hook.
func antigravity(script string, input []byte, out, errOut io.Writer) (int, error) {
	var in antigravityInput
	if err := json.Unmarshal(input, &in); err != nil {
		return 0, fmt.Errorf("input: %w", err)
	}
	call, err := in.claude()
	if err != nil {
		return 0, err
	}
	payload, err := json.Marshal(call)
	if err != nil {
		return 0, err
	}
	res, err := run(script, payload, call.Cwd)
	if err != nil {
		return 0, err
	}
	if _, err := errOut.Write(res.stderr); err != nil {
		return 0, err
	}
	return 0, json.NewEncoder(out).Encode(antigravityReply(in.Event, res))
}

func (in antigravityInput) claude() (claudeInput, error) {
	var tools map[string]string
	if err := json.Unmarshal(antigravityToolsJSON, &tools); err != nil {
		return claudeInput{}, err
	}
	call := claudeInput{
		Session: in.Session, Transcript: in.Transcript, Cwd: in.Cwd, Event: in.Event,
		Tool: in.ToolCall.Name, ToolInput: maps.Clone(in.ToolCall.Args),
	}
	if call.Cwd == "" && len(in.WorkspacePaths) > 0 {
		call.Cwd = in.WorkspacePaths[0]
	}
	if name, ok := tools[call.Tool]; ok {
		call.Tool = name
	}
	if command, ok := in.ToolCall.Args["CommandLine"]; ok {
		call.ToolInput["command"] = command
	}
	// Which of these a tool uses differs between versions of the CLI.
	for _, arg := range []string{"Path", "TargetFile", "AbsolutePath"} {
		if path, ok := in.ToolCall.Args[arg].(string); ok && path != "" {
			path, err := absolute(call.Cwd, path)
			if err != nil {
				return claudeInput{}, err
			}
			call.ToolInput["file_path"] = path
			break
		}
	}
	return call, nil
}

func antigravityReply(event string, res result) antigravityAnswer {
	var reply antigravityAnswer
	switch event {
	case "PreToolUse":
		switch decision, reason := res.verdict(); decision {
		case "allow", "ask", "deny":
			reply.Decision, reply.Reason = decision, reason
		}
	case "PostToolUse":
		if res.code == 2 {
			reply.OverwriteResult = "The tool ran, but a hook reported a problem:\n" + res.feedback()
		}
	case "SessionStart":
		// Claude Code takes plain text on stdout as context too.
		text := res.answer.Context
		if !res.isJSON {
			text = strings.TrimSpace(string(res.stdout))
		}
		if text != "" {
			var s step
			s.Message.Text = text
			reply.InjectSteps = []step{s}
		}
	}
	return reply
}
