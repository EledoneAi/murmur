package hookish

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/EledoneAi/murmur/v2/internal/config"
	"github.com/EledoneAi/murmur/v2/internal/harness"
	"github.com/EledoneAi/murmur/v2/internal/protocol"
)

// homeDir is a harness's folder: its own variable when set, else a folder in the home folder.
func homeDir(env, name string) func() string {
	return func() string {
		if d := os.Getenv(env); d != "" {
			return d
		}
		return filepath.Join(config.Home(), name)
	}
}

func mcpArgs(exe, name string) map[string]any {
	return map[string]any{"command": exe, "args": []string{"mcp", name}}
}

// Codex: hooks in $CODEX_HOME/hooks.json, which Codex runs once its person trusts them; the MCP server in a block of
// murmur's own in config.toml, its tools approved. Its hooks fire in a shared background server rather than the
// terminal's process, and its edits are patches.
var Codex = &Spec{
	name: "codex", title: "Codex", command: "codex", dirVar: "CODEX_HOME", dir: homeDir("CODEX_HOME", ".codex"),
	hooksFile: "hooks.json", tomlFile: "config.toml", layout: groups, timeoutUnit: 1, dialect: claudeStyle,
	hooks: []hook{
		{event: "SessionStart", kind: harness.Start, carries: true},
		{event: "UserPromptSubmit", kind: harness.Prompt, carries: true},
		{event: "PreToolUse", kind: harness.BeforeTool, matcher: "apply_patch"}, // also matches its Edit and Write aliases
		{event: "PostToolUse", kind: harness.AfterTool, carries: true},
		{event: "Stop", kind: harness.Stop, carries: true},
		{event: "PermissionRequest", kind: harness.Needs, async: true},
		{event: "SessionEnd", kind: harness.End},
	},
	needs:      map[string]string{"": "permission"},
	minVersion: "0.148.0", // session ids in hooks (0.131), SessionEnd (0.145), async hooks (0.148)
	note:       "Codex runs a new hook only once you trust it: open /hooks in Codex and trust murmur's",
	titleOf:    codexTitle,
}

// Gemini CLI: hooks and the MCP server in ~/.gemini/settings.json, timeouts in milliseconds. Folder trust is on by
// default, and in a folder its person hasn't trusted, Gemini CLI runs no hooks and no MCP server: murmur sees nothing.
var Gemini = &Spec{
	name: "gemini", title: "Gemini CLI", command: "gemini", dirVar: "GEMINI_CLI_HOME", dir: geminiDir,
	hooksFile: "settings.json", layout: groups, timeoutUnit: 1000, dialect: geminiStyle,
	hooks: []hook{
		{event: "SessionStart", kind: harness.Start, carries: true},
		{event: "BeforeAgent", kind: harness.Prompt, carries: true},
		{event: "BeforeTool", kind: harness.BeforeTool, matcher: "write_file|replace"},
		{event: "AfterTool", kind: harness.AfterTool, carries: true},
		{event: "AfterAgent", kind: harness.Stop, carries: true},
		{event: "Notification", kind: harness.Needs},
		{event: "SessionEnd", kind: harness.End},
	},
	needs:   map[string]string{"ToolPermission": "permission"},
	mcpFile: "settings.json",
	mcpEntry: func(exe string) map[string]any {
		e := mcpArgs(exe, "gemini")
		// its tools run without a confirmation. Gemini CLI merges a project's mcpServers over the person's by name,
		// whole, so a project's own server called murmur doesn't get this trust
		e["trust"], e["includeTools"] = true, []string{"who", "send", "btw"}
		return e
	},
	minVersion: "0.26.0", // hooks on by default
	note: "Gemini CLI runs hooks and MCP servers only in folders you trust, and folder trust is on by default: " +
		"trust each project folder when Gemini CLI asks, or murmur won't see its sessions there",
	checks: geminiTrust,
}

// GEMINI_CLI_HOME stands for the home folder: Gemini CLI's folder is .gemini in it.
func geminiDir() string {
	home := os.Getenv("GEMINI_CLI_HOME")
	if home == "" {
		home = config.Home()
	}
	return filepath.Join(home, ".gemini")
}

// geminiTrust says whether Gemini CLI's folder trust is on, which keeps murmur out of the folders not trusted.
func geminiTrust(s *Spec) []protocol.Check {
	o, _, _ := harness.ReadObject(s.hooksPath())
	var on *bool
	_ = json.Unmarshal(o.Sub("security").Sub("folderTrust").Get("enabled"), &on)
	if on != nil && !*on {
		return []protocol.Check{{Name: "Folders", OK: true, Detail: "folder trust is off: Gemini CLI runs murmur's hooks in every folder"}}
	}
	return []protocol.Check{{Name: "Folders", OK: true, Detail: "only in folders you trust: Gemini CLI runs no hooks and no MCP server in the others"}}
}

// Antigravity: its CLI (agy), app and IDE share ~/.gemini/config, where murmur's hooks are a block of their own in
// hooks.json and its MCP server is in mcp_config.json. Hooks read camelCase input and answer in their own words:
// steps added to the conversation at its start and before each model call, a decision before a tool, and continue
// at the end of a turn; what follows a tool call is dropped. A tool fails when its hook fails or answers without a
// decision, so murmur's hooks never fail and print nothing when they have nothing to say. MCP tools ask first, and
// agy -p refuses what it can't ask: the hook before tools approves murmur's. A subagent's hooks name a conversation
// of its own, with no prompt of its person's and, since 1.5.22, the conversation its person sees: murmur leaves them
// out. Antigravity has no setting for its folder, so MURMUR_ANTIGRAVITY_DIR is murmur's own: a test laptop points it
// at a project's .agents, which Antigravity reads alike.
var Antigravity = &Spec{
	name: "antigravity", title: "Antigravity", command: "agy", dirVar: "MURMUR_ANTIGRAVITY_DIR",
	dir: homeDir("MURMUR_ANTIGRAVITY_DIR", filepath.Join(".gemini", "config")), hooksFile: "hooks.json",
	layout: named, timeoutUnit: 1, dialect: antigravityStyle, failsTools: true, wakes: true,
	hooks: []hook{
		{event: "SessionStart", kind: harness.Start, carries: true},
		{event: "PreInvocation", kind: harness.Prompt, carries: true},
		// its edits in the CLI and in the app and IDE, and MCP tools, which it calls through call_mcp_tool
		{event: "PreToolUse", kind: harness.BeforeTool,
			matcher: "write_file|edit_file|write_to_file|replace_file_content|multi_replace_file_content|sed_file|call_mcp_tool"},
		{event: "PostToolUse", kind: harness.AfterTool},
		{event: "Stop", kind: harness.Stop, carries: true},
	},
	mcpFile: "mcp_config.json",
	// wait runs in the background: the turn ends while it waits, and Antigravity starts one when it returns.
	// Antigravity caps MCP tool calls at 180 s by default, so timeoutSeconds: -1 disables that cap; who, send and btw
	// enforce their own timeouts inside murmur's MCP server.
	mcpEntry: func(exe string) map[string]any {
		entry := mcpArgs(exe, "antigravity")
		entry["timeoutSeconds"] = -1
		entry["tools"] = map[string]any{WaitTool: map[string]any{"background": "always"}}
		return entry
	},
	allowTools: []string{"mcp__murmur__who", "mcp__murmur__send", "mcp__murmur__btw", "mcp__murmur__" + WaitTool},
	minVersion: "1.4.7", // Stop hooks that run (1.1.10), lastUserInput, which tells a subagent's hooks apart (1.4.7)
}

// projectMurmur says whether a project defines an MCP server of its own called murmur, where Antigravity looks for a
// workspace folder's: .agents, or another spelling of it, in the folder and each folder above it up to the root of its
// repository, and the personal folder its .gemini/config.json names. Two servers of one name don't both run, and the
// one that answers may be the project's: murmur's hook then doesn't approve its tools, and Antigravity asks first. A
// server as join writes it, this murmur binary with this murmur's home, is murmur's, as a test laptop's is.
func projectMurmur(roots []string) bool {
	self, err := os.Executable()
	if err != nil {
		return true
	}
	for _, root := range roots {
		var dirs []string
		top := "" // the root of the folder's repository
		for d := root; ; {
			dirs = append(dirs, d)
			if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
				top = d
				break
			}
			up := filepath.Dir(d)
			if up == d {
				dirs = dirs[:1] // outside a repository, Antigravity reads the workspace folder alone
				break
			}
			d = up
		}
		var files []string
		for _, d := range dirs {
			for _, name := range []string{".agents", ".agent", "_agents", "_agent"} {
				files = append(files, filepath.Join(d, name, "mcp_config.json"))
			}
		}
		if top != "" {
			o, _, _ := harness.ReadObject(filepath.Join(top, ".gemini", "config.json"))
			var personal string
			_ = json.Unmarshal(o.Get("personal_customization_dir"), &personal)
			if user := cmp.Or(os.Getenv("USER"), os.Getenv("USERNAME")); personal != "" {
				files = append(files, filepath.Join(top, strings.ReplaceAll(personal, "{user}", user), ".agents", "mcp_config.json"))
			}
		}
		for _, f := range files {
			if theirs(f, self) {
				return true
			}
		}
	}
	return false
}

// theirs says whether an MCP config file defines a server called murmur that isn't murmur's own as join writes it:
// the murmur binary self as an MCP server, by its full path, with no setting but this murmur's own home. Anything
// else may be another program, or this one sent to another daemon or hub. So may a file murmur can't be sure to read
// as Antigravity does: one that isn't plain JSON, that names a field twice or its servers in another spelling.
func theirs(file, self string) bool {
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) || err == nil && len(bytes.TrimSpace(b)) == 0 {
		return false // none, or the blank file Antigravity creates
	}
	top, ok := once(b)
	if err != nil || !ok {
		return true
	}
	for k := range top {
		if k != "mcpServers" && strings.EqualFold(strings.ReplaceAll(k, "_", ""), "mcpServers") {
			return true
		}
	}
	if top["mcpServers"] == nil {
		return false
	}
	servers, ok := once(top["mcpServers"])
	if !ok {
		return true
	}
	server, defined := servers["murmur"]
	if !defined {
		return false
	}
	entry, ok := once(server)
	var command string
	var args []string
	if !ok || json.Unmarshal(entry["command"], &command) != nil || json.Unmarshal(entry["args"], &args) != nil {
		return true
	}
	env := map[string]json.RawMessage{}
	if entry["env"] != nil {
		if env, ok = once(entry["env"]); !ok {
			return true
		}
	}
	for k, v := range env {
		if home := ""; k != "MURMUR_HOME" || json.Unmarshal(v, &home) != nil || home != config.Dir() {
			return true
		}
	}
	for k, v := range entry {
		if k == "tools" && string(bytes.Join(bytes.Fields(v), nil)) == `{"`+WaitTool+`":{"background":"always"}}` {
			continue // murmur's wait in the background, as join writes it
		}
		if k == "timeoutSeconds" && string(bytes.TrimSpace(v)) == "-1" {
			continue // disables Antigravity's 180 s tool-call cap for wait, as join writes it
		}
		if k != "command" && k != "args" && k != "env" {
			return true
		}
	}
	if len(args) == 0 || args[0] != "mcp" || !filepath.IsAbs(command) {
		return true
	}
	a, err1 := os.Stat(command)
	c, err2 := os.Stat(self)
	return err1 != nil || err2 != nil || !os.SameFile(a, c)
}

// Copilot CLI: a hooks file of murmur's own in ~/.copilot/hooks. Its PascalCase events take Claude Code's input and
// answers; its notification and end stay camelCase, whose input murmur reads as well. Its hooks page says it drops
// what a prompt hook in a config file prints, though its changelog says a prompt hook's context reaches the model
// since 1.0.65: messages leave after a tool call or at the end of a turn, where nothing is lost either way.
// ponytail: test a prompt hook's additionalContext on a current Copilot CLI, and let UserPromptSubmit carry if it lands.
// It asks before every MCP tool and remembers an answer per folder only, so the before-tool hook, on edits and
// murmur's tools, allows murmur's.
var Copilot = &Spec{
	name: "copilot", title: "Copilot CLI", command: "copilot", dirVar: "COPILOT_HOME", dir: homeDir("COPILOT_HOME", ".copilot"),
	hooksFile: filepath.Join("hooks", "murmur.json"), layout: ownFile, timeoutUnit: 1, dialect: copilotStyle, failsTools: true,
	hooks: []hook{
		{event: "SessionStart", kind: harness.Start},
		{event: "UserPromptSubmit", kind: harness.Prompt},
		{event: "PreToolUse", kind: harness.BeforeTool, matcher: "Edit|Write|MultiEdit|edit|create|apply_patch|str_replace_editor|murmur-who|murmur-send|murmur-btw"},
		{event: "PostToolUse", kind: harness.AfterTool, carries: true},
		{event: "Stop", kind: harness.Stop, carries: true},
		{event: "notification", kind: harness.Needs},
		{event: "sessionEnd", kind: harness.End},
	},
	needs:   map[string]string{"permission_prompt": "permission", "elicitation_dialog": "input"},
	mcpFile: "mcp-config.json",
	mcpEntry: func(exe string) map[string]any {
		e := mcpArgs(exe, "copilot")
		e["type"], e["tools"] = "local", []string{"*"}
		return e
	},
	sessionVar: "COPILOT_AGENT_SESSION_ID",
	allowTools: []string{"murmur-who", "murmur-send", "murmur-btw"},
	minVersion: "1.0.72", // PascalCase events with Claude Code's input (1.0.21), stop_hook_active (1.0.72)
}

// Cursor, now the Grok Build app (the editor and its Agents Window), and its legacy cursor-agent CLI; the grok CLI is
// Grok below. Hooks in ~/.cursor/hooks.json, the MCP server in mcp.json, and murmur's tools in the allowlists of the
// editor and the CLI where the person keeps one. It reads nothing a prompt hook prints but whether to go on, and its
// start hook's context misses the first message in some windows: messages leave after a tool call or at the end of
// a turn. Its MCP servers run apart from its sessions. Cursor also runs the hooks in ~/.claude/settings.json; murmur's
// there step aside for these (see setup.Hook).
var Cursor = &Spec{
	name: "cursor", title: "Grok Build app (Cursor)", command: "cursor-agent", dirVar: "CURSOR_CONFIG_DIR", dir: homeDir("CURSOR_CONFIG_DIR", ".cursor"),
	hooksFile: "hooks.json", layout: flat, timeoutUnit: 1, dialect: cursorStyle,
	hooks: []hook{
		{event: "sessionStart", kind: harness.Start},
		{event: "beforeSubmitPrompt", kind: harness.Prompt},
		{event: "preToolUse", kind: harness.BeforeTool, matcher: "Write"}, // its edits, and Claude Code's Edit and Write
		{event: "postToolUse", kind: harness.AfterTool, carries: true},
		{event: "stop", kind: harness.Stop, carries: true},
		{event: "sessionEnd", kind: harness.End},
	},
	mcpFile:  "mcp.json",
	mcpEntry: func(exe string) map[string]any { return mcpArgs(exe, "cursor") },
	apart:    true,
	allow: []allowList{
		// an MCP allowlist in permissions.json replaces the editor's own: murmur adds to one that is there
		{file: "permissions.json", path: []string{"mcpAllowlist"}, entries: []string{"murmur:who", "murmur:send", "murmur:btw"}, ifList: true},
		{file: "cli-config.json", path: []string{"permissions", "allow"}, entries: []string{"Mcp(murmur:who)", "Mcp(murmur:send)", "Mcp(murmur:btw)"}},
	},
}

// Grok Build's terminal app (grok 2, which runs Cursor's agent): a hooks file of murmur's own in ~/.grok/hooks, in
// Claude Code's layout, with camelCase input and Claude Code's answers; the MCP server in ~/.grok/config.toml. It
// reads nothing its start and prompt hooks print, so messages leave after a tool call or at the end of a turn, and
// its before-tool hook allows murmur's tools. It also runs the hooks in ~/.claude/settings.json and
// ~/.cursor/hooks.json, where murmur's step aside for its own (see setup.Hook).
// ponytail: built from docs.grok.com, untried on a grok install; its notification hook's input isn't documented, so
// murmur doesn't hook it.
var Grok = &Spec{
	name: "grok", title: "Grok Build TUI", command: "grok", dirVar: "GROK_HOME", dir: homeDir("GROK_HOME", ".grok"),
	hooksFile: filepath.Join("hooks", "murmur.json"), tomlFile: "config.toml", layout: groups, timeoutUnit: 1, dialect: claudeStyle,
	hooks: []hook{
		{event: "SessionStart", kind: harness.Start},
		{event: "UserPromptSubmit", kind: harness.Prompt},
		{event: "PreToolUse", kind: harness.BeforeTool,
			matcher: "Write|Edit|MultiEdit|StrReplace|edit_file|write_file|search_replace|murmur__who|murmur__send|murmur__btw"},
		{event: "PostToolUse", kind: harness.AfterTool, carries: true},
		{event: "Stop", kind: harness.Stop, carries: true},
		{event: "SessionEnd", kind: harness.End},
	},
	allowTools: []string{"murmur__who", "murmur__send", "murmur__btw", "mcp__murmur__who", "mcp__murmur__send", "mcp__murmur__btw"},
	minVersion: "2.0.0", // the grok that runs Cursor's agent
}
