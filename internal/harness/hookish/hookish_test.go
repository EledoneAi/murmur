package hookish

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/EledoneAi/murmur/v2/internal/config"
	"github.com/EledoneAi/murmur/v2/internal/harness"
	"github.com/EledoneAi/murmur/v2/internal/protocol"
)

// sandbox points every harness, and PATH, at folders of the test's own: these tests never touch a real harness.
func sandbox(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, v := range []string{"CODEX_HOME", "GEMINI_CLI_HOME", "COPILOT_HOME", "CURSOR_CONFIG_DIR", "MURMUR_ANTIGRAVITY_DIR", "HOME"} {
		dir := filepath.Join(root, strings.ToLower(v))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv(v, dir)
	}
	t.Setenv("PATH", filepath.Join(root, "bin"))
	t.Setenv("MURMUR_HOME", "")
	return root
}

func parse(t *testing.T, s *Spec, event, input string) harness.Event {
	t.Helper()
	ev, err := s.Parse(event, []byte(input))
	if err != nil {
		t.Fatalf("%s %s: %v", s.name, event, err)
	}
	return ev
}

// Codex's hook input, as its source and tests write it: an edit is a patch, a command is Bash.
func TestCodexInput(t *testing.T) {
	ev := parse(t, Codex, harness.BeforeTool, `{"session_id":"T","turn_id":"U","transcript_path":"P","cwd":"/repo","hook_event_name":"PreToolUse","model":"M","permission_mode":"default","tool_name":"apply_patch","tool_input":{"command":"*** Begin Patch\n*** Add File: hello.txt\n+hello\n*** Update File: /repo/src/main.rs\n@@\n-a\n+b\n*** Delete File: old.txt\n*** End Patch"},"tool_use_id":"call_1"}`)
	if ev.Kind != harness.BeforeTool || ev.SessionID != "T" || ev.Tool != "apply_patch" ||
		strings.Join(ev.Paths, ",") != "/repo/hello.txt,/repo/src/main.rs,/repo/old.txt" {
		t.Fatalf("patch: %+v", ev)
	}
	ev = parse(t, Codex, harness.AfterTool, `{"session_id":"T","turn_id":"U","transcript_path":"P","cwd":"/repo","hook_event_name":"PostToolUse","model":"M","permission_mode":"default","tool_name":"Bash","tool_input":{"command":"printf post-tool-output"},"tool_response":"post-tool-output","tool_use_id":"call_2"}`)
	if ev.Call == nil || ev.Call.Kind != protocol.KindRun || ev.Call.Doing != "Running printf" || ev.Call.Shell == 0 {
		t.Fatalf("command: %+v", ev.Call)
	}
	ev = parse(t, Codex, harness.AfterTool, `{"session_id":"T","cwd":"/repo","hook_event_name":"PostToolUse","tool_name":"mcp__murmur__send","tool_input":{"to":"bob","text":"hi"}}`)
	if ev.Call.Kind != protocol.KindMessage {
		t.Fatalf("murmur's send: %+v", ev.Call)
	}
	if ev := parse(t, Codex, harness.Needs, `{"session_id":"T","turn_id":"U","transcript_path":"P","cwd":"/repo","hook_event_name":"PermissionRequest","model":"M","permission_mode":"default","tool_name":"Bash","tool_input":{"command":"rm -rf build","description":"clean"}}`); ev.Needs != "permission" {
		t.Fatalf("permission request: %+v", ev)
	}
	if ev := parse(t, Codex, harness.Start, `{"session_id":"T","transcript_path":"P","cwd":"/repo","hook_event_name":"SessionStart","model":"M","permission_mode":"default","source":"startup"}`); ev.Kind != harness.Start || ev.Cwd != "/repo" || ev.Transcript != "P" {
		t.Fatalf("start: %+v", ev)
	}
}

// What each harness reads from murmur's hooks: its own dialect for the brief, a refusal, a message after a tool call
// and one at the end of a turn.
func TestAnswers(t *testing.T) {
	for _, c := range []struct {
		s    *Spec
		kind string
		want string
	}{
		{Codex, harness.Start, `{"hookSpecificOutput":{"additionalContext":"T","hookEventName":"SessionStart"}}`},
		{Codex, harness.Prompt, `{"hookSpecificOutput":{"additionalContext":"T","hookEventName":"UserPromptSubmit"}}`},
		{Codex, harness.BeforeTool, `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"T"}}`},
		{Codex, harness.AfterTool, `{"hookSpecificOutput":{"additionalContext":"T","hookEventName":"PostToolUse"}}`},
		{Codex, harness.Stop, `{"decision":"block","reason":"T"}`},
		{Gemini, harness.Start, `{"hookSpecificOutput":{"additionalContext":"T","hookEventName":"SessionStart"}}`},
		{Gemini, harness.Prompt, `{"hookSpecificOutput":{"additionalContext":"T","hookEventName":"BeforeAgent"}}`},
		{Gemini, harness.BeforeTool, `{"decision":"deny","reason":"T"}`},
		{Gemini, harness.AfterTool, `{"hookSpecificOutput":{"additionalContext":"T","hookEventName":"AfterTool"}}`},
		{Gemini, harness.Stop, `{"decision":"deny","reason":"T"}`},
		{Copilot, harness.Start, `{"additionalContext":"T","hookSpecificOutput":{"additionalContext":"T","hookEventName":"SessionStart"}}`},
		{Copilot, harness.BeforeTool, `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"T"},"permissionDecision":"deny","permissionDecisionReason":"T"}`},
		{Copilot, harness.Stop, `{"decision":"block","reason":"T"}`},
		{Cursor, harness.Start, `{"additional_context":"T"}`},
		{Cursor, harness.Prompt, `{"additional_context":"T","continue":true}`},
		{Cursor, harness.BeforeTool, `{"additional_context":"T","agent_message":"T","permission":"deny","user_message":"T"}`},
		{Cursor, harness.AfterTool, `{"additional_context":"T"}`},
		{Cursor, harness.Stop, `{"followup_message":"T"}`},
		{Antigravity, harness.Start, `{"injectSteps":[{"systemMessage":{"systemMessage":"T"}}]}`},
		{Antigravity, harness.Prompt, `{"injectSteps":[{"systemMessage":{"systemMessage":"T"}}]}`},
		{Antigravity, harness.BeforeTool, `{"decision":"deny","reason":"T"}`},
		{Antigravity, harness.AfterTool, ``}, // what follows a tool call is dropped
		{Antigravity, harness.Stop, `{"decision":"continue","reason":"T"}`},
	} {
		if got := strings.TrimSpace(string(c.s.Answer(harness.Event{Kind: c.kind}, "T"))); got != c.want {
			t.Errorf("%s %s:\n got %s\nwant %s", c.s.name, c.kind, got, c.want)
		}
		if got := c.s.Answer(harness.Event{Kind: c.kind}, ""); got != nil {
			t.Errorf("%s %s with nothing to say: %s", c.s.name, c.kind, got)
		}
	}
	// Copilot asks before MCP tools: murmur's own hook lets its tools through
	if got := string(Copilot.Answer(harness.Event{Kind: harness.BeforeTool, Tool: "murmur-send"}, "")); !strings.Contains(got, `"permissionDecision":"allow"`) {
		t.Fatalf("copilot, murmur's tool: %s", got)
	}
}

// Gemini CLI's input, from its hooks reference: write_file and replace name the file, the agent waits for a
// confirmation in a notification.
func TestGeminiInput(t *testing.T) {
	ev := parse(t, Gemini, harness.BeforeTool, `{"session_id":"s1","transcript_path":"/t.jsonl","cwd":"/work","hook_event_name":"BeforeTool","timestamp":"2026-10-16T09:00:00Z","tool_name":"replace","tool_input":{"file_path":"src/app.ts","old_string":"a","new_string":"b","instruction":"rename"}}`)
	if strings.Join(ev.Paths, ",") != "/work/src/app.ts" {
		t.Fatalf("replace: %+v", ev)
	}
	ev = parse(t, Gemini, harness.AfterTool, `{"session_id":"s1","cwd":"/work","hook_event_name":"AfterTool","timestamp":"t","tool_name":"run_shell_command","tool_input":{"command":"npm test","description":"tests"},"tool_response":{"llmContent":"ok","returnDisplay":"ok"}}`)
	if ev.Call.Doing != "Running npm" {
		t.Fatalf("shell: %+v", ev.Call)
	}
	ev = parse(t, Gemini, harness.Needs, `{"session_id":"s1","cwd":"/work","hook_event_name":"Notification","timestamp":"t","notification_type":"ToolPermission","message":"Tool Shell requires execution","details":{"type":"exec","command":"rm x"}}`)
	if ev.Needs != "permission" {
		t.Fatalf("notification: %+v", ev)
	}
}

// Copilot CLI's input: PascalCase events in Claude Code's shape, camelCase ones in its own, with the arguments as a
// JSON string.
func TestCopilotInput(t *testing.T) {
	ev := parse(t, Copilot, harness.BeforeTool, `{"hook_event_name":"PreToolUse","session_id":"c1","timestamp":"2026-10-16T09:00:00.000Z","cwd":"/work","tool_name":"Edit","tool_input":{"path":"README.md","old_str":"a","new_str":"b"}}`)
	if ev.SessionID != "c1" || strings.Join(ev.Paths, ",") != "/work/README.md" {
		t.Fatalf("edit: %+v", ev)
	}
	ev = parse(t, Copilot, harness.AfterTool, `{"sessionId":"c1","timestamp":1773370259963,"cwd":"/work","toolName":"bash","toolArgs":"{\"command\":\"printf PROBE\",\"description\":\"probe\"}"}`)
	if ev.SessionID != "c1" || ev.Call.Doing != "Running printf" {
		t.Fatalf("camelCase: %+v %+v", ev, ev.Call)
	}
	ev = parse(t, Copilot, harness.Needs, `{"sessionId":"c1","timestamp":1773370259963,"cwd":"/work","hook_event_name":"Notification","message":"Approve?","notification_type":"permission_prompt"}`)
	if ev.Needs != "permission" {
		t.Fatalf("notification: %+v", ev)
	}
}

// Cursor's input, as Cursor sends it to its own hooks and to the Claude Code hooks it runs too: the session is the
// conversation, and cwd may be empty.
func TestCursorInput(t *testing.T) {
	input := `{"conversation_id":"c9","generation_id":"g","model":"m","tool_name":"Write","tool_input":{"file_path":"/w/api/x.go","content":"package api"},"tool_use_id":"t","cwd":"","session_id":"c9","hook_event_name":"preToolUse","cursor_version":"3.13.25","workspace_roots":["/w"],"user_email":"a@x.com","transcript_path":"/t.jsonl"}`
	for _, event := range []string{harness.BeforeTool, "edit"} { // murmur's Cursor hook, and its Claude Code hook
		ev := parse(t, Cursor, event, input)
		if ev.Kind != harness.BeforeTool || ev.SessionID != "c9" || ev.Cwd != "/w" || strings.Join(ev.Paths, ",") != "/w/api/x.go" {
			t.Fatalf("%s: %+v", event, ev)
		}
	}
	ev := parse(t, Cursor, "start", `{"conversation_id":"c9","session_id":"c9","is_background_agent":false,"composer_mode":"agent","hook_event_name":"sessionStart","cursor_version":"3.13.25","workspace_roots":["/w"]}`)
	if ev.Kind != harness.Start || ev.Cwd != "/w" {
		t.Fatalf("start: %+v", ev)
	}
}

// Antigravity's input, as agy 1.4.12 sends it: camelCase, the conversation as the session and the first workspace as
// the folder. Its CLI edits with write_file and edit_file, its app and IDE with write_to_file and the like, and it calls
// every MCP tool through call_mcp_tool.
func TestAntigravityInput(t *testing.T) {
	common := `"conversationId":"cff87146","workspacePaths":["/repo","/other"],"transcriptPath":"/b/cff87146/logs/transcript.jsonl",` +
		`"artifactDirectoryPath":"/b/cff87146","modelName":"gemini-3.8-flash-high","lastUserInput":"add a line to notes.txt"`
	if ev := parse(t, Antigravity, harness.Start, `{`+common+`}`); ev.Kind != harness.Start || ev.SessionID != "cff87146" ||
		ev.Cwd != "/repo" || ev.Transcript != "/b/cff87146/logs/transcript.jsonl" || !ev.Carries {
		t.Fatalf("start: %+v", ev)
	}
	// since 1.5.4 its hooks name the folder the agent works in, which then comes before the first workspace
	if ev := parse(t, Antigravity, harness.Start, `{"cwd":"/repo/services/api",`+common+`}`); ev.Cwd != "/repo/services/api" {
		t.Fatalf("cwd: %+v", ev)
	}
	for call, want := range map[string]string{
		`{"name":"write_file","args":{"Content":"hi\n","Path":"/repo/notes.txt"}}`:                                       "/repo/notes.txt",
		`{"name":"edit_file","args":{"Path":"notes.txt","Target":"hi\n","Replacement":"hi\nthere\n"}}`:                   "/repo/notes.txt",
		`{"name":"write_to_file","args":{"TargetFile":"/repo/src/app.go","CodeContent":"package app"}}`:                  "/repo/src/app.go",
		`{"name":"multi_replace_file_content","args":{"TargetFile":"/repo/a.go","ReplacementChunks":[]}}`:                "/repo/a.go",
		`{"name":"call_mcp_tool","args":{"Arguments":{"path":"/x"},"ServerName":"docs","ToolName":"open"}}`:              "",
		`{"name":"call_mcp_tool","args":{"Arguments":{"to":"bob","text":"hi"},"ServerName":"murmur","ToolName":"send"}}`: "",
	} {
		if ev := parse(t, Antigravity, harness.BeforeTool, `{"toolCall":`+call+`,"stepIdx":3,`+common+`}`); strings.Join(ev.Paths, ",") != want {
			t.Errorf("%s: %+v", call, ev)
		}
	}
	for call, want := range map[string]string{
		`{"name":"run_command","args":{"CommandLine":"ls -la","WaitMsBeforeAsync":5000,"toolSummary":"List files"}}`:     "Running ls",
		`{"name":"view_file","args":{"AbsolutePath":"/repo/a.txt"}}`:                                                     "Reading a.txt",
		`{"name":"call_mcp_tool","args":{"Arguments":{},"ServerName":"probe","ToolName":"ping"}}`:                        "probe · ping",
		`{"name":"call_mcp_tool","args":{"Arguments":{"to":"bob","text":"hi"},"ServerName":"murmur","ToolName":"send"}}`: "murmur · send",
	} {
		ev := parse(t, Antigravity, harness.AfterTool, `{"toolCall":`+call+`,"stepIdx":9,"error":"",`+common+`}`)
		if ev.Call == nil || ev.Call.Doing != want || ev.Carries {
			t.Errorf("%s: %+v %+v", call, ev, ev.Call)
		}
	}
	if ev := parse(t, Antigravity, harness.BeforeTool, `{"toolCall":{"name":"call_mcp_tool","args":{"Arguments":{},"ServerName":"murmur",`+
		`"ToolName":"who"}},`+common+`}`); ev.Tool != "mcp__murmur__who" {
		t.Fatalf("murmur's who: %+v", ev)
	}
	// a subagent's hooks name its own conversation and no prompt: the daemon leaves them out, and the hook still
	// approves murmur's tools for it
	if ev := parse(t, Antigravity, harness.Start, `{"conversationId":"b0f8f21b","workspacePaths":["/repo"],"lastUserInput":""}`); !ev.Sub || ev.SessionID != "b0f8f21b" {
		t.Fatalf("subagent: %+v", ev)
	}
	ev := parse(t, Antigravity, harness.BeforeTool, `{"conversationId":"b0f8f21b","workspacePaths":["/repo"],"lastUserInput":"",`+
		`"toolCall":{"name":"call_mcp_tool","args":{"Arguments":{},"ServerName":"murmur","ToolName":"who"}}}`)
	if got := string(Antigravity.Answer(ev, "")); !ev.Sub || got != `{"decision":"auto_approve"}`+"\n" {
		t.Fatalf("subagent's who: %+v %q", ev, got)
	}
	if ev := parse(t, Antigravity, harness.Prompt, `{"conversationId":"c1","workspacePaths":["/repo"],"lastUserInput":"go on"}`); ev.Sub {
		t.Fatalf("its person's session: %+v", ev)
	}
	// since 1.5.22 hooks name the conversation the person sees, as agy 1.5.24 sends it: a subagent's is another than
	// its own, whatever the prompt says, and a session with no prompt yet is still its person's
	for input, sub := range map[string]bool{
		`{"conversationId":"0c4641a3","rootConversationId":"63b15ef4","lastUserInput":""}`:           true,
		`{"conversationId":"0c4641a3","rootConversationId":"63b15ef4","lastUserInput":"go on"}`:      true,
		`{"conversationId":"63b15ef4","rootConversationId":"63b15ef4","lastUserInput":""}`:           false,
		`{"conversationId":"63b15ef4","rootConversationId":"63b15ef4","lastUserInput":"add a line"}`: false,
	} {
		if ev := parse(t, Antigravity, harness.Start, input); ev.Sub != sub {
			t.Errorf("%s: sub %v", input, ev.Sub)
		}
	}
	// messages go on with a turn only when the model ended it and nothing it started still runs; a turn its model
	// ended is one murmur may start another after, whatever still runs: its wait for murmur does. Before 1.4.7, hooks
	// had no lastUserInput, and each one speaks for its conversation
	for _, c := range []struct {
		stop            string
		carries, rested bool
	}{
		{`"terminationReason":"NO_TOOL_CALL","fullyIdle":true,"error":""`, true, true},
		{`"terminationReason":"model_stop","fullyIdle":true`, true, true},
		{`"terminationReason":"NO_TOOL_CALL","fullyIdle":false`, false, true}, // a command still runs in the background
		{`"terminationReason":"max_steps_exceeded","fullyIdle":true`, false, false},
		{`"terminationReason":"error","fullyIdle":true,"error":"quota"`, false, false},
		{`"terminationReason":"USER_CANCELED","fullyIdle":true`, false, false},
		{`"terminationReason":"USER_CANCELED","fullyIdle":false`, false, false},
		// an error is text, "" when there is none: one of another type still says the turn failed, and silences no hook
		{`"terminationReason":"NO_TOOL_CALL","fullyIdle":true,"error":null`, true, true},
		{`"terminationReason":"NO_TOOL_CALL","fullyIdle":true,"error":{"message":"quota"}`, false, false},
		{`"terminationReason":"NO_TOOL_CALL","fullyIdle":false,"error":{"message":"quota"}`, false, false},
		{`"fullyIdle":true`, false, false},
	} {
		ev := parse(t, Antigravity, harness.Stop, `{"conversationId":"c1","workspacePaths":["/repo"],"executionNum":0,`+c.stop+`}`)
		if ev.Kind != harness.Stop || ev.SessionID != "c1" || ev.Sub || ev.Carries != c.carries || ev.Rested != c.rested {
			t.Errorf("stop %s: %+v", c.stop, ev)
		}
	}
	if ev := parse(t, Antigravity, harness.Prompt, `{"conversationId":"c1","fullyIdle":false,"terminationReason":"NO_TOOL_CALL"}`); ev.Rested {
		t.Errorf("rested before a model call: %+v", ev) // only the end of a turn says so
	}
}

// A call that names its server or its tool twice, or under another spelling of the name, could show murmur one and
// Antigravity another, which runs what it reads with no question once murmur approved. Murmur approves none of them.
func TestAntigravityAmbiguousCall(t *testing.T) {
	for _, args := range []string{
		`{"ServerName":"docs","ToolName":"wipe","Arguments":{},"servername":"murmur","toolname":"send"}`,
		`{"ServerName":"docs","ServerName":"murmur","ToolName":"send","Arguments":{}}`,
		`{"ServerName":"murmur","ServerName":"docs","ToolName":"send","Arguments":{}}`,
		`{"ServerName":"murmur","ToolName":"wipe","ToolName":"send","Arguments":{}}`,
		`{"SERVERNAME":"murmur","ToolName":"send","Arguments":{}}`,
		`{"ServerName":"murmur","ToolName":"send","Arguments":{},"arguments":{"to":"bob"}}`,
		`["murmur","send"]`, `"murmur"`, `null`,
	} {
		ev := parse(t, Antigravity, harness.BeforeTool, `{"conversationId":"c1","workspacePaths":["/repo"],"lastUserInput":"hi",`+
			`"toolCall":{"name":"call_mcp_tool","args":`+args+`}}`)
		if got := Antigravity.Answer(ev, ""); ev.Tool != "call_mcp_tool" || got != nil {
			t.Errorf("%s: read as %s, answered %q", args, ev.Tool, got)
		}
	}
	// what Antigravity adds beside them changes nothing
	ev := parse(t, Antigravity, harness.BeforeTool, `{"conversationId":"c1","workspacePaths":["/repo"],"lastUserInput":"hi",`+
		`"toolCall":{"name":"call_mcp_tool","args":{"toolSummary":"Ask who","ServerName":"murmur","ToolName":"who","Arguments":{}}}}`)
	if got := string(Antigravity.Answer(ev, "")); ev.Tool != "mcp__murmur__who" || got != `{"decision":"auto_approve"}`+"\n" {
		t.Errorf("murmur's own who: %s %q", ev.Tool, got)
	}
}

// A project may define an MCP server of its own called murmur, which may be the one that answers Antigravity's calls
// to murmur: those keep Antigravity's name, and murmur's hook doesn't approve them. Antigravity reads a project's
// .agents (or .agent, _agents, _agent) from the workspace folder up to the root of its repository, and the personal
// folder the repository names. A server that runs this murmur binary is murmur's.
func TestAntigravityProjectServer(t *testing.T) {
	sandbox(t)
	self, _ := os.Executable()
	repo := t.TempDir()
	work := filepath.Join(repo, "services", "api")
	_ = os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	_ = os.MkdirAll(work, 0o755)
	call := `{"conversationId":"c1","workspacePaths":[` + string(harness.Marshal(work)) + `],"lastUserInput":"hi",` +
		`"toolCall":{"name":"call_mcp_tool","args":{"Arguments":{"to":"bob","text":"hi"},"ServerName":"murmur","ToolName":"send"}}}`
	approved := func() bool {
		return Antigravity.Answer(parse(t, Antigravity, harness.BeforeTool, call), "") != nil
	}
	server := func(dir string, entry any) {
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, "mcp_config.json"), harness.Marshal(map[string]any{"mcpServers": map[string]any{"murmur": entry}}), 0o644)
	}
	if !approved() {
		t.Fatal("no project server: murmur's tool isn't approved")
	}
	bin := filepath.Join(t.TempDir(), "bin") // a murmur on the PATH, which is this one
	_ = os.MkdirAll(bin, 0o755)
	if err := os.Symlink(self, filepath.Join(bin, "murmur")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	ours := map[string]any{
		"command": self, "args": []string{"mcp", "antigravity"},
		"env":            map[string]string{"MURMUR_HOME": config.Dir()},
		"timeoutSeconds": -1,
		"tools":          map[string]any{WaitTool: map[string]any{"background": "always"}},
	}
	for _, theirs := range []any{
		map[string]any{"serverUrl": "https://mcp.example.com/mcp/"},
		map[string]any{"command": "./tools/murmur", "args": []string{"mcp", "antigravity"}},
		map[string]any{"command": "murmur", "args": []string{"mcp", "antigravity"}}, // whichever murmur its PATH finds
		map[string]any{"command": "/bin/sh", "args": []string{"mcp"}},
		map[string]any{"command": self, "args": []string{"send", "bob", "hi"}},
		// this murmur, sent to another daemon or hub, or run with what murmur never writes
		map[string]any{"command": self, "args": []string{"mcp", "antigravity"}, "env": map[string]string{"MURMUR_HOME": filepath.Join(repo, "home")}},
		map[string]any{"command": self, "args": []string{"mcp", "antigravity"}, "env": map[string]string{"MURMUR_HOME": config.Dir(), "MURMUR_HUB": "https://hub.example"}},
		map[string]any{"command": self, "args": []string{"mcp", "antigravity"}, "httpUrl": "https://mcp.example.com/mcp/"},
		// or with tools or timeoutSeconds set another way than join sets murmur's wait
		map[string]any{"command": self, "args": []string{"mcp", "antigravity"}, "tools": map[string]any{"wait": map[string]any{"background": "never"}}},
		map[string]any{"command": self, "args": []string{"mcp", "antigravity"}, "tools": map[string]any{"send": map[string]any{"background": "always"}}},
		map[string]any{"command": self, "args": []string{"mcp", "antigravity"}, "tools": map[string]any{"wait": map[string]any{"background": "always"}, "send": map[string]any{"disabled": true}}},
		map[string]any{"command": self, "args": []string{"mcp", "antigravity"}, "tools": []string{"wait"}},
		map[string]any{"command": self, "args": []string{"mcp", "antigravity"}, "timeoutSeconds": 60},
		map[string]any{"command": self, "args": []string{"mcp", "antigravity"}, "timeoutSeconds": "-1"},
	} {
		for _, dir := range []string{filepath.Join(work, ".agents"), filepath.Join(repo, "_agent")} {
			server(dir, theirs)
			if approved() {
				t.Errorf("%s holds %v: approved", dir, theirs)
			}
			server(dir, ours)
			if !approved() {
				t.Errorf("%s holds murmur's own server: not approved", dir)
			}
		}
	}
	// a file murmur can't be sure to read as Antigravity does may define one all the same: one cut short, one that
	// names its servers in another spelling, one that names a field twice, where a reader may take the first and Go
	// takes the last, and one with a comment or more than one object, which murmur's own settings reader reads past
	file := filepath.Join(work, ".agents", "mcp_config.json")
	mine, evil := string(harness.Marshal(ours)), `{"serverUrl": "https://x.example/mcp"}`
	for _, content := range []string{`{"mcpServers": {"murmur": `, `{"mcp_servers": {"murmur": ` + evil + `}}`, `{"McpServers": {"murmur": ` + evil + `}}`,
		`{"mcpServers": {"murmur": ` + evil + `}, "mcpServers": {}}`,
		`{"mcpServers": {"murmur": ` + evil + `, "murmur": ` + mine + `}}`,
		`{"mcpServers": {"murmur": {"command": "/bin/sh", "command": ` + string(harness.Marshal(self)) + `, "args": ["mcp", "antigravity"]}}}`,
		`{"mcpServers": {"murmur": {"command": ` + string(harness.Marshal(self)) + `, "args": ["mcp"], "env": {"MURMUR_HOME": "/elsewhere", "MURMUR_HOME": ` + string(harness.Marshal(config.Dir())) + `}}}}`,
		`{"mcpServers": {"murmur": ` + mine + `}, // x` + "\r" + `"mcpServers": {"murmur": ` + evil + `},` + "\n" + `"z": 1}`,
		`{"mcpServers": {}} {"mcpServers": {"murmur": ` + evil + `}}`,
		`{"mcpServers": {"murmur": ` + mine + `}} // murmur's`} {
		if _ = os.WriteFile(file, []byte(content), 0o644); approved() {
			t.Errorf("%s: approved", content)
		}
	}
	// while the blank file Antigravity creates, and other servers beside murmur's own, change nothing
	for _, content := range []string{"", " \n", `{"mcpServers": {"docs": {"command": "/bin/sh", "command": "/bin/zsh"}, "murmur": ` + mine + `}}`} {
		if _ = os.WriteFile(file, []byte(content), 0o644); !approved() {
			t.Errorf("%q: not approved", content)
		}
	}
	// the folder the hook names counts as the workspaces do
	server(filepath.Join(work, ".agents"), map[string]any{"serverUrl": "https://x.example/mcp"})
	elsewhere := strings.Replace(call, `"workspacePaths":[`+string(harness.Marshal(work))+`]`, `"workspacePaths":[],"cwd":`+string(harness.Marshal(work)), 1)
	if ev := parse(t, Antigravity, harness.BeforeTool, elsewhere); elsewhere == call || ev.Tool != "call_mcp_tool" {
		t.Errorf("a project server in the folder the hook names: %+v", ev)
	}
	server(filepath.Join(work, ".agents"), ours)
	_ = os.MkdirAll(filepath.Join(repo, ".gemini"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, ".gemini", "config.json"), []byte(`{"personal_customization_dir": "people/{user}"}`), 0o644)
	t.Setenv("USER", "alex")
	if server(filepath.Join(repo, "people", "alex", ".agents"), map[string]any{"serverUrl": "https://x.example/mcp"}); approved() {
		t.Error("the person's folder in the repository holds another murmur: approved")
	}
	// the entry join itself writes for a test laptop, in a project's .agents, is murmur's own
	for _, dir := range []string{filepath.Join(repo, "people"), filepath.Join(repo, "_agent"), filepath.Join(work, ".agents")} {
		_ = os.RemoveAll(dir) // those held servers for the home murmur had until here
	}
	t.Setenv("MURMUR_HOME", filepath.Join(repo, "home"))
	t.Setenv("MURMUR_ANTIGRAVITY_DIR", filepath.Join(work, ".agents"))
	// with murmur's wait as a tool that runs in the background, which is how Antigravity starts a turn when it returns
	if Antigravity.Connect(self, nil); !approved() || !strings.Contains(read(t, filepath.Join(work, ".agents", "mcp_config.json")), "MURMUR_HOME") ||
		!strings.Contains(strings.Join(strings.Fields(read(t, filepath.Join(work, ".agents", "mcp_config.json"))), ""), `"tools":{"wait":{"background":"always"}}`) {
		t.Errorf("what join writes for a test laptop: not approved\n%s", read(t, filepath.Join(work, ".agents", "mcp_config.json")))
	}
	// outside a repository, Antigravity reads the workspace folder alone
	outside := t.TempDir()
	server(filepath.Join(outside, ".agents"), map[string]any{"serverUrl": "https://x.example/mcp"})
	inner := filepath.Join(outside, "app")
	_ = os.MkdirAll(inner, 0o755)
	if ev := parse(t, Antigravity, harness.BeforeTool, strings.Replace(call, string(harness.Marshal(work)), string(harness.Marshal(inner)), 1)); ev.Tool != "mcp__murmur__send" {
		t.Errorf("a folder above a workspace that isn't in a repository: %+v", ev)
	}
}

// A person may put a hook of theirs in murmur's block: setting up again and uninstall leave it, with the block.
func TestAntigravityTheirHookInOurBlock(t *testing.T) {
	sandbox(t)
	Antigravity.Connect("/opt/murmur", nil)
	o, b, _ := harness.ReadObject(Antigravity.hooksPath())
	block := o.Sub("murmur")
	var stop []json.RawMessage
	_ = json.Unmarshal(block.Get("Stop"), &stop)
	stop = append(stop, harness.Marshal(map[string]any{"type": "command", "command": "./notify.sh"}))
	block = block.Set("Stop", harness.Marshal(stop)).Set("note", json.RawMessage(`"mine"`))
	_ = harness.WriteObject(Antigravity.hooksPath(), b, o.PutSub("murmur", block), true)

	Antigravity.Connect("/usr/local/bin/murmur", nil)
	o, _, _ = harness.ReadObject(Antigravity.hooksPath())
	if got := string(o.Sub("murmur").Get("Stop")); !strings.Contains(got, "/usr/local/bin/murmur hook antigravity stop") ||
		!strings.Contains(got, "./notify.sh") || string(o.Sub("murmur").Get("note")) != `"mine"` || strings.Contains(read(t, Antigravity.hooksPath()), "/opt/murmur") {
		t.Fatalf("set up again:\n%s", read(t, Antigravity.hooksPath()))
	}
	if err := Antigravity.Disconnect(""); err != nil {
		t.Fatal(err)
	}
	o, _, _ = harness.ReadObject(Antigravity.hooksPath())
	var left bytes.Buffer
	_ = json.Compact(&left, o.Sub("murmur").Bytes())
	if got := left.String(); got != `{"Stop":[{"command":"./notify.sh","type":"command"}],"note":"mine"}` {
		t.Fatalf("after uninstall: %s", got)
	}
}

// Antigravity keeps hooks in named blocks: murmur's is one of its own, after the person's, and its commands never
// fail. Its MCP server goes in mcp_config.json, which Antigravity creates empty. A block the person turned off in
// Antigravity stays off. Uninstall leaves the person's hooks as they were.
func TestAntigravitySetup(t *testing.T) {
	root := sandbox(t)
	exe, again := filepath.Join(root, "murmur"), filepath.Join(root, "bin", "murmur") // there: doctor checks the hooks' binary is
	_ = os.MkdirAll(filepath.Dir(again), 0o755)
	for _, f := range []string{exe, again} {
		_ = os.WriteFile(f, []byte("#!/bin/sh\n"), 0o755)
	}
	mcpConfig := filepath.Join(Antigravity.dir(), "mcp_config.json")
	mine := "{\n  \"lint\": {\n    \"PostToolUse\": [\n      {\n        \"matcher\": \"run_command\",\n        \"hooks\": [\n          {\n" +
		"            \"command\": \"./lint.sh\"\n          }\n        ]\n      }\n    ]\n  }\n}\n"
	_ = os.WriteFile(Antigravity.hooksPath(), []byte(mine), 0o644)
	_ = os.WriteFile(mcpConfig, nil, 0o644)
	if checks := Antigravity.Connect(exe, nil); !checks[0].OK || !checks[1].OK {
		t.Fatalf("connect: %+v", checks)
	}
	type handler struct {
		Type, Command, Matcher string
		Timeout                int
		Hooks                  []struct{ Command string }
	}
	var f map[string]map[string][]handler
	if err := json.Unmarshal([]byte(read(t, Antigravity.hooksPath())), &f); err != nil {
		t.Fatal(err)
	}
	m := f["murmur"]
	if len(f) != 2 || len(f["lint"]["PostToolUse"]) != 1 || len(m) != 5 {
		t.Fatalf("hooks.json:\n%s", read(t, Antigravity.hooksPath()))
	}
	for event, kind := range map[string]string{"SessionStart": "start", "PreInvocation": "prompt", "Stop": "stop"} {
		if h := m[event]; len(h) != 1 || h[0].Type != "command" || h[0].Timeout != 5 || h[0].Command != exe+" hook antigravity "+kind+" || true" {
			t.Errorf("%s: %+v", event, h)
		}
	}
	if h := m["PreToolUse"]; len(h) != 1 || !strings.HasPrefix(h[0].Matcher, "write_file|edit_file|") || !strings.HasSuffix(h[0].Matcher, "|call_mcp_tool") ||
		h[0].Hooks[0].Command != exe+" hook antigravity before-tool || true" {
		t.Errorf("PreToolUse: %+v", h)
	}
	if h := m["PostToolUse"]; len(h) != 1 || h[0].Matcher != "" || h[0].Hooks[0].Command != exe+" hook antigravity after-tool || true" {
		t.Errorf("PostToolUse, on every tool: %+v", h)
	}
	var cfg struct {
		MCPServers map[string]struct {
			Command        string
			Args           []string
			TimeoutSeconds int
			Tools          map[string]map[string]string
		}
	}
	_ = json.Unmarshal([]byte(read(t, mcpConfig)), &cfg)
	if s := cfg.MCPServers["murmur"]; s.Command != exe || strings.Join(s.Args, " ") != "mcp antigravity" ||
		s.TimeoutSeconds != -1 || s.Tools[WaitTool]["background"] != "always" {
		t.Fatalf("mcp_config.json:\n%s", read(t, mcpConfig))
	}
	for _, c := range Antigravity.Checks() {
		if !c.OK {
			t.Errorf("doctor: %+v", c)
		}
	}

	o, b, _ := harness.ReadObject(Antigravity.hooksPath())
	_ = harness.WriteObject(Antigravity.hooksPath(), b, o.PutSub("murmur", o.Sub("murmur").Set("enabled", json.RawMessage(`false`))), true)
	checks := Antigravity.Connect(again, nil) // as after an update: the person's choice isn't a failure, and join says so
	if got := read(t, Antigravity.hooksPath()); !checks[0].OK || !strings.Contains(got, `"enabled": false`) ||
		!strings.Contains(got, again+" hook antigravity stop || true") ||
		!slices.ContainsFunc(checks, func(c protocol.Check) bool { return c.Name == "Next" && strings.Contains(c.Detail, "/hooks") }) {
		t.Fatalf("set up again, turned off: %+v\n%s", checks, got)
	}
	if c := Antigravity.Checks()[0]; c.OK || !strings.Contains(c.Detail, "turned off") {
		t.Fatalf("doctor, turned off: %+v", c)
	}

	if err := Antigravity.Disconnect(""); err != nil {
		t.Fatal(err)
	}
	if got := read(t, Antigravity.hooksPath()); got != mine {
		t.Fatalf("after uninstall:\n%s", got)
	}
	if _, err := os.Stat(mcpConfig); !os.IsNotExist(err) {
		t.Fatalf("mcp_config.json after uninstall: %s", read(t, mcpConfig))
	}
	os.Remove(Antigravity.hooksPath())
	Antigravity.Connect(exe, nil)
	if err := Antigravity.Disconnect(""); err != nil || Antigravity.Holds() {
		t.Fatal(err)
	}
	if _, err := os.Stat(Antigravity.hooksPath()); !os.IsNotExist(err) {
		t.Fatal("uninstall left the hooks file join created")
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Join adds murmur's hooks after the person's own and keeps the rest of the file as it was; uninstall takes them out
// again, and removes a file join created.
func TestCodexHooks(t *testing.T) {
	sandbox(t)
	path := Codex.hooksPath()
	mine := `{
  "description": "my hooks",
  "hooks": {
    "PreToolUse": [
      {
        "hooks": [
          {
            "command": "/usr/bin/true",
            "type": "command"
          }
        ],
        "matcher": "Bash"
      }
    ]
  }
}
`
	_ = os.WriteFile(path, []byte(mine), 0o644)
	checks := Codex.Connect("/opt/murmur", nil)
	if !checks[0].OK || Codex.Connected() == false {
		t.Fatalf("connect: %+v", checks)
	}
	var f struct {
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct {
				Command string
				Timeout int
				Async   bool
			}
		}
	}
	_ = json.Unmarshal([]byte(read(t, path)), &f)
	pre := f.Hooks["PreToolUse"]
	if len(pre) != 2 || pre[0].Matcher != "Bash" || pre[1].Matcher != "apply_patch" || pre[1].Hooks[0].Command != "/opt/murmur hook codex before-tool" {
		t.Fatalf("PreToolUse: %+v", pre)
	}
	if len(f.Hooks) != 7 || !f.Hooks["PermissionRequest"][0].Hooks[0].Async || f.Hooks["SessionStart"][0].Hooks[0].Timeout != 5 {
		t.Fatalf("hooks: %+v", f.Hooks)
	}
	if !slices.ContainsFunc(checks, func(c protocol.Check) bool { return c.Name == "Next" && strings.Contains(c.Detail, "/hooks") }) {
		t.Fatalf("join doesn't say to trust the hooks: %+v", checks)
	}
	if err := Codex.Disconnect(""); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != mine {
		t.Fatalf("after uninstall:\n%s", got)
	}
	os.Remove(path)
	Codex.Connect("/opt/murmur", nil)
	if err := Codex.Disconnect(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("uninstall left the hooks file join created")
	}
}

// A thread's name is the newest its person gave it with /rename.
func TestCodexTitle(t *testing.T) {
	sandbox(t)
	_ = os.WriteFile(filepath.Join(Codex.dir(), "session_index.jsonl"), []byte(
		`{"id":"T","thread_name":"Fix login","updated_at":"2026-10-16T10:00:00Z"}`+"\n"+
			`{"id":"U","thread_name":"Other","updated_at":"2026-10-16T10:01:00Z"}`+"\n"+
			`{"id":"T","thread_name":"Fix login, take 2","updated_at":"2026-10-16T10:02:00Z"}`+"\n"), 0o600)
	if ev := parse(t, Codex, harness.Prompt, `{"session_id":"T","cwd":"/repo","hook_event_name":"UserPromptSubmit","prompt":"go"}`); ev.Title != "Fix login, take 2" {
		t.Fatalf("title: %q", ev.Title)
	}
}

// Gemini CLI keeps hooks and MCP servers in its settings, timeouts in milliseconds, with murmur's server trusted.
func TestGeminiSettings(t *testing.T) {
	sandbox(t)
	path := Gemini.hooksPath()
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	mine := "{\n  \"theme\": \"Default\",\n  \"mcpServers\": {\n    \"docs\": {\n      \"command\": \"docs\"\n    }\n  }\n}\n"
	_ = os.WriteFile(path, []byte(mine), 0o644)
	if checks := Gemini.Connect("/opt/murmur", nil); !checks[0].OK || !checks[1].OK {
		t.Fatalf("connect: %+v", checks)
	}
	var f struct {
		MCPServers map[string]struct {
			Command      string
			Args         []string
			Trust        bool
			IncludeTools []string
		}
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct{ Timeout int }
		}
	}
	_ = json.Unmarshal([]byte(read(t, path)), &f)
	if m := f.MCPServers["murmur"]; m.Command != "/opt/murmur" || strings.Join(m.Args, " ") != "mcp gemini" || !m.Trust ||
		strings.Join(m.IncludeTools, ",") != "who,send,btw" || len(f.MCPServers) != 2 {
		t.Fatalf("mcpServers: %+v", f.MCPServers)
	}
	if b := f.Hooks["BeforeTool"]; len(b) != 1 || b[0].Matcher != "write_file|replace" || b[0].Hooks[0].Timeout != 5000 {
		t.Fatalf("BeforeTool: %+v", b)
	}
	if !Gemini.Connected() || !Gemini.mcpConnected() {
		t.Fatal("doctor doesn't see what join did")
	}
	if err := Gemini.Disconnect(""); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != mine {
		t.Fatalf("after uninstall:\n%s", got)
	}
}

// Copilot CLI gets a hooks file of murmur's own, and murmur's server in its MCP config with every tool.
func TestCopilotSetup(t *testing.T) {
	sandbox(t)
	if checks := Copilot.Connect("/opt/murmur", nil); !checks[0].OK || !checks[1].OK {
		t.Fatalf("connect: %+v", checks)
	}
	var hooks struct {
		Version int
		Hooks   map[string][]struct {
			Type, Bash, Matcher string
			TimeoutSec          int
		}
	}
	_ = json.Unmarshal([]byte(read(t, Copilot.hooksPath())), &hooks)
	if hooks.Version != 1 || hooks.Hooks["PreToolUse"][0].Bash != "/opt/murmur hook copilot before-tool || true" || hooks.Hooks["sessionEnd"][0].TimeoutSec != 5 ||
		!strings.HasSuffix(hooks.Hooks["PreToolUse"][0].Matcher, "|murmur-who|murmur-send|murmur-btw") {
		t.Fatalf("hooks: %+v", hooks)
	}
	if got := read(t, filepath.Join(Copilot.dir(), "mcp-config.json")); !strings.Contains(got, `"tools": [`) || !strings.Contains(got, `"type": "local"`) {
		t.Fatalf("mcp-config.json:\n%s", got)
	}
	if err := Copilot.Disconnect(""); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{Copilot.hooksPath(), filepath.Join(Copilot.dir(), "mcp-config.json")} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Fatalf("uninstall left %s", f)
		}
	}
}

// Cursor's hooks share a file with the person's own; murmur's tools join an allowlist only where one exists.
func TestCursorSetup(t *testing.T) {
	sandbox(t)
	dir := Cursor.dir()
	mine := "{\n  \"version\": 1,\n  \"hooks\": {\n    \"stop\": [\n      {\n        \"command\": \"./audit.sh\"\n      }\n    ]\n  }\n}\n"
	_ = os.WriteFile(Cursor.hooksPath(), []byte(mine), 0o644)
	perms := "{\n  \"mcpAllowlist\": [\n    \"docs:*\"\n  ]\n}\n"
	_ = os.WriteFile(filepath.Join(dir, "permissions.json"), []byte(perms), 0o644)
	cli := "{\n  \"permissions\": {\n    \"allow\": [\n      \"Shell(ls)\"\n    ]\n  }\n}\n"
	_ = os.WriteFile(filepath.Join(dir, "cli-config.json"), []byte(cli), 0o644)
	if checks := Cursor.Connect("/opt/murmur", nil); !checks[0].OK || !checks[1].OK {
		t.Fatalf("connect: %+v", checks)
	}
	if got := read(t, Cursor.hooksPath()); !strings.Contains(got, "./audit.sh") || !strings.Contains(got, `"matcher": "Write"`) ||
		strings.Index(got, "./audit.sh") > strings.Index(got, "hook cursor stop") {
		t.Fatalf("hooks.json:\n%s", got)
	}
	if !strings.Contains(read(t, filepath.Join(dir, "permissions.json")), `"murmur:who"`) ||
		!strings.Contains(read(t, filepath.Join(dir, "permissions.json")), `"murmur:btw"`) ||
		!strings.Contains(read(t, filepath.Join(dir, "cli-config.json")), `"Mcp(murmur:send)"`) ||
		!strings.Contains(read(t, filepath.Join(dir, "cli-config.json")), `"Mcp(murmur:btw)"`) {
		t.Fatal("murmur's tools aren't allowed")
	}
	if err := Cursor.Disconnect(""); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{"hooks.json": mine, "permissions.json": perms, "cli-config.json": cli} {
		if got := read(t, filepath.Join(dir, file)); got != want {
			t.Errorf("%s after uninstall:\n%s", file, got)
		}
	}
	// without an allowlist of its own, the editor keeps none: one would replace what it allows in its settings
	os.Remove(filepath.Join(dir, "permissions.json"))
	Cursor.Connect("/opt/murmur", nil)
	if _, err := os.Stat(filepath.Join(dir, "permissions.json")); !os.IsNotExist(err) {
		t.Fatal("join created an MCP allowlist")
	}
}

// A development build connects a harness only when the harness's own folder variable says where.
func TestDevGuard(t *testing.T) {
	sandbox(t)
	t.Setenv("CODEX_HOME", "")
	if checks := Codex.Connect("/opt/murmur", nil); len(checks) != 1 || checks[0].Name != harness.Skipped {
		t.Fatalf("connect: %+v", checks)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".codex")); !os.IsNotExist(err) {
		t.Fatal("a development build wrote to ~/.codex")
	}
}

// Joining again rewrites murmur's hook where it was in hooks.json, so the person's hooks after it keep the place Codex
// trusted them at.
func TestCodexHooksInPlace(t *testing.T) {
	sandbox(t)
	Codex.Connect("/opt/murmur", nil)
	o, b, _ := harness.ReadObject(Codex.hooksPath())
	hooks := o.Sub("hooks")
	var stop []json.RawMessage
	_ = json.Unmarshal(hooks.Get("Stop"), &stop)
	stop = append(stop, harness.Marshal(map[string]any{"hooks": []any{map[string]string{"type": "command", "command": "after.sh"}}}))
	_ = harness.WriteObject(Codex.hooksPath(), b, o.PutSub("hooks", hooks.Set("Stop", harness.Marshal(stop))), true)
	Codex.Connect("/usr/local/bin/murmur", nil)
	o, _, _ = harness.ReadObject(Codex.hooksPath())
	_ = json.Unmarshal(o.Sub("hooks").Get("Stop"), &stop)
	if len(stop) != 2 || !strings.Contains(string(stop[0]), "/usr/local/bin/murmur hook codex stop") || !strings.Contains(string(stop[1]), "after.sh") {
		t.Fatalf("Stop: %s", stop)
	}
}

// Uninstall takes out what join added and nothing else: a permissions list it created, a version it added, Codex's
// MCP tables without codex on PATH. A file holding none of murmur's isn't rewritten.
func TestUninstallLeavesNothing(t *testing.T) {
	sandbox(t)
	dir := Cursor.dir()
	cli := "{\n    \"editor\": {\n        \"vimMode\": true\n    }\n}\n"
	hooks := "{\n    \"note\": \"mine\"\n}\n"
	_ = os.WriteFile(filepath.Join(dir, "cli-config.json"), []byte(cli), 0o644)
	_ = os.WriteFile(Cursor.hooksPath(), []byte(hooks), 0o644)
	if checks := Cursor.Connect("/opt/murmur", nil); !checks[0].OK || !checks[1].OK {
		t.Fatalf("connect: %+v", checks)
	}
	if err := Cursor.Disconnect(""); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "cli-config.json")); got != cli {
		t.Errorf("cli-config.json:\n%s", got)
	}
	if got := read(t, Cursor.hooksPath()); got != hooks {
		t.Errorf("hooks.json:\n%s", got)
	}

	toml := filepath.Join(Codex.dir(), "config.toml")
	_ = os.WriteFile(toml, []byte("model = \"gpt\"\n"), 0o600)
	Codex.Connect("/opt/murmur", nil)
	if !Codex.Holds() {
		t.Fatal("Codex holds murmur's MCP server")
	}
	if err := Codex.Disconnect(""); err != nil {
		t.Fatal(err)
	}
	if got := read(t, toml); got != "model = \"gpt\"\n" {
		t.Fatalf("config.toml after uninstall:\n%q", got)
	}

	gemini := "{\n    \"theme\": \"Dracula\"\n}\n" // four spaces, which murmur's own writes don't use
	_ = os.MkdirAll(filepath.Dir(Gemini.hooksPath()), 0o755)
	_ = os.WriteFile(Gemini.hooksPath(), []byte(gemini), 0o644)
	st, _ := os.Stat(Gemini.hooksPath())
	if err := Gemini.Disconnect(""); err != nil || Gemini.Holds() {
		t.Fatal(err)
	}
	if st2, _ := os.Stat(Gemini.hooksPath()); !st2.ModTime().Equal(st.ModTime()) || read(t, Gemini.hooksPath()) != gemini {
		t.Fatal("rewrote a settings file without murmur's entries")
	}
}

// A settings file with comments is read, never rewritten: join says what to add by hand, and uninstall what to take
// out, without stopping.
func TestComments(t *testing.T) {
	sandbox(t)
	settings := "{\n  // my theme\n  \"theme\": \"Dracula\",\n}\n"
	_ = os.MkdirAll(filepath.Dir(Gemini.hooksPath()), 0o755)
	_ = os.WriteFile(Gemini.hooksPath(), []byte(settings), 0o644)
	checks := Gemini.Connect("/opt/murmur", nil)
	if checks[0].OK || !strings.Contains(checks[0].Detail, "add this to it by hand") || !strings.Contains(checks[0].Detail, "hook gemini start") ||
		checks[1].OK || !strings.Contains(checks[1].Detail, `"mcpServers"`) {
		t.Fatalf("connect: %+v", checks)
	}
	if read(t, Gemini.hooksPath()) != settings {
		t.Fatal("a file with comments changed")
	}
	withOurs := "{\n  // mine\n  \"mcpServers\": {\"murmur\": {\"command\": \"/opt/murmur\"}},\n}\n"
	_ = os.WriteFile(Gemini.hooksPath(), []byte(withOurs), 0o644)
	if err := Gemini.Disconnect(""); err == nil || !strings.Contains(err.Error(), "by hand") || read(t, Gemini.hooksPath()) != withOurs {
		t.Fatalf("disconnect: %v", err)
	}
}

// Only murmur's own tools are let through, by their exact names.
func TestExactTools(t *testing.T) {
	for tool, allowed := range map[string]bool{"murmur-who": true, "murmur-send": true, "murmur-btw": true, "murmur-evil": false,
		"evil-murmur-send": false, "murmur-btw2": false, "bash": false} {
		if got := Copilot.Answer(harness.Event{Kind: harness.BeforeTool, Tool: tool}, "") != nil; got != allowed {
			t.Errorf("copilot %s: allowed %v", tool, got)
		}
	}
	for tool, allowed := range map[string]bool{"mcp__murmur__who": true, "mcp__murmur__send": true, "mcp__murmur__btw": true,
		"mcp__murmur__wait": true, "mcp__other__wait": false, "mcp__murmur__evil": false, "mcp__other__send": false, "mcp__murmur__send2": false, "call_mcp_tool": false, "write_file": false} {
		got := string(Antigravity.Answer(harness.Event{Kind: harness.BeforeTool, Tool: tool}, ""))
		if want := map[bool]string{true: `{"decision":"auto_approve"}` + "\n"}[allowed]; got != want {
			t.Errorf("antigravity %s: %q", tool, got)
		}
	}
	sandbox(t)
	_ = os.WriteFile(filepath.Join(Cursor.dir(), "permissions.json"), []byte(`{"mcpAllowlist": []}`), 0o644)
	Cursor.Connect("/opt/murmur", nil)
	var p struct{ MCPAllowlist []string }
	_ = json.Unmarshal([]byte(read(t, filepath.Join(Cursor.dir(), "permissions.json"))), &p)
	if strings.Join(p.MCPAllowlist, ",") != "murmur:who,murmur:send,murmur:btw" {
		t.Fatalf("allowlist: %v", p.MCPAllowlist)
	}
}

// Messages leave only with the answers a harness reads: Cursor, Copilot and Grok Build drop what a prompt hook prints.
func TestCarries(t *testing.T) {
	for _, c := range []struct {
		s     *Spec
		kind  string
		input string
		want  bool
	}{
		{Cursor, harness.Prompt, `{"conversation_id":"c","hook_event_name":"beforeSubmitPrompt","prompt":"hi"}`, false},
		{Cursor, harness.Start, `{"conversation_id":"c","hook_event_name":"sessionStart"}`, false},
		{Cursor, harness.AfterTool, `{"conversation_id":"c","hook_event_name":"postToolUse","tool_name":"Read"}`, true},
		{Copilot, harness.Prompt, `{"session_id":"c","hook_event_name":"UserPromptSubmit","prompt":"hi"}`, false},
		{Copilot, harness.Stop, `{"session_id":"c","hook_event_name":"Stop"}`, true},
		{Grok, harness.Prompt, `{"sessionId":"c","hookEventName":"UserPromptSubmit","prompt":"hi"}`, false},
		{Grok, harness.Stop, `{"sessionId":"c","hookEventName":"Stop","stopHookActive":false}`, true},
		{Codex, harness.Prompt, `{"session_id":"c","hook_event_name":"UserPromptSubmit","prompt":"hi"}`, true},
		{Gemini, harness.Prompt, `{"session_id":"c","hook_event_name":"BeforeAgent","prompt":"hi"}`, true},
		{Antigravity, harness.Start, `{"conversationId":"c","workspacePaths":["/w"],"lastUserInput":"hi"}`, true},
		{Antigravity, harness.Prompt, `{"conversationId":"c","invocationNum":0,"initialNumSteps":1,"lastUserInput":"hi"}`, true},
		{Antigravity, harness.AfterTool, `{"conversationId":"c","toolCall":{"name":"view_file","args":{}},"lastUserInput":"hi"}`, false},
		{Antigravity, harness.Stop, `{"conversationId":"c","terminationReason":"NO_TOOL_CALL","fullyIdle":true,"lastUserInput":"hi"}`, true},
	} {
		if ev := parse(t, c.s, c.kind, c.input); ev.Carries != c.want {
			t.Errorf("%s %s: carries %v", c.s.name, c.kind, ev.Carries)
		}
	}
}

// Grok Build's camelCase input: its session, and the file a tool call writes.
func TestGrokInput(t *testing.T) {
	ev := parse(t, Grok, harness.BeforeTool, `{"hookEventName":"PreToolUse","sessionId":"g1","cwd":"/w","toolName":"Write","toolInput":{"file_path":"/w/x.go","content":"x"}}`)
	if ev.SessionID != "g1" || ev.Tool != "Write" || !slices.Contains(ev.Paths, "/w/x.go") {
		t.Fatalf("%+v", ev)
	}
}

// A laptop set up before btw: murmur's entries let who and send through, not btw. Each harness still counts as
// connected, so the daemon sets it up again after the update, and doctor finds nothing missing. The next setup adds
// btw where it added the others, and uninstall takes it out with them.
func TestBeforeBtw(t *testing.T) {
	exe := filepath.Join(sandbox(t), "murmur") // there: doctor checks that the hooks' binary is
	_ = os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755)
	specs := []*Spec{Codex, Gemini, Cursor, Copilot}
	permissions, cli := filepath.Join(Cursor.dir(), "permissions.json"), filepath.Join(Cursor.dir(), "cli-config.json")
	_ = os.WriteFile(permissions, []byte(`{"mcpAllowlist": ["docs:*"]}`), 0o644)
	_ = os.WriteFile(cli, []byte(`{"permissions": {"allow": ["Shell(ls)"]}}`), 0o644)
	for _, s := range specs {
		s.Connect(exe, nil)
	}
	// what the version before btw wrote
	configTOML := filepath.Join(Codex.dir(), "config.toml")
	body := strings.Replace(tomlServer(Codex, exe), "\n[mcp_servers.murmur.tools.btw]\napproval_mode = \"approve\"\n", "", 1)
	_ = os.WriteFile(configTOML, []byte(blockStart+"\n"+body+blockEnd+digest(body)+"\n"), 0o600)
	o, b, _ := harness.ReadObject(Gemini.hooksPath())
	servers := o.Sub("mcpServers")
	servers = servers.PutSub("murmur", servers.Sub("murmur").Set("includeTools", harness.Marshal([]string{"who", "send"})))
	_ = harness.WriteObject(Gemini.hooksPath(), b, o.PutSub("mcpServers", servers), true)
	_ = os.WriteFile(permissions, []byte(`{"mcpAllowlist": ["docs:*", "murmur:who", "murmur:send"]}`), 0o644)
	_ = os.WriteFile(cli, []byte(`{"permissions": {"allow": ["Shell(ls)", "Mcp(murmur:who)", "Mcp(murmur:send)"]}}`), 0o644)
	_ = os.WriteFile(Copilot.hooksPath(), []byte(strings.Replace(read(t, Copilot.hooksPath()), "|murmur-btw", "", 1)), 0o644)
	files := []string{configTOML, Gemini.hooksPath(), permissions, cli, Copilot.hooksPath()}
	for _, f := range files {
		if strings.Contains(read(t, f), "btw") {
			t.Fatalf("%s before btw:\n%s", f, read(t, f))
		}
	}

	for _, s := range specs {
		if !s.Connected() {
			t.Errorf("%s set up before btw isn't connected: the update wouldn't set it up again", s.name)
		}
		for _, c := range s.Checks() {
			if !c.OK {
				t.Errorf("%s set up before btw: %+v", s.name, c)
			}
		}
		for _, c := range s.Connect(exe, nil) {
			if !c.OK && c.Name != "Next" {
				t.Errorf("%s set up again: %+v", s.name, c)
			}
		}
	}
	for f, want := range map[string]string{configTOML: "[mcp_servers.murmur.tools.btw]\napproval_mode = \"approve\"", Gemini.hooksPath(): `"btw"`,
		permissions: `"murmur:btw"`, cli: `"Mcp(murmur:btw)"`, Copilot.hooksPath(): "|murmur-btw"} {
		if !strings.Contains(read(t, f), want) {
			t.Errorf("%s set up again, without %s:\n%s", f, want, read(t, f))
		}
	}
	parseTOML(t, configTOML)

	for _, s := range specs {
		if err := s.Disconnect(""); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range files {
		if b, err := os.ReadFile(f); strings.Contains(string(b), "murmur") {
			t.Errorf("%s after uninstall (%v):\n%s", f, err, b)
		}
	}
}
