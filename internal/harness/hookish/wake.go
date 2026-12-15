package hookish

import (
	"context"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/EledoneAi/murmur/v2/internal/harness"
)

// Antigravity runs its hooks only while its agent works, so a session that waits for its person hears nothing. It
// starts a turn when a tool its agent left running in the background ends. So murmur's MCP server has a wait tool,
// which join marks as one that runs in the background; as a turn starts, while none runs, murmur asks the agent to
// call it with its work; the daemon holds the call, and lets it go when a message comes for the session while it
// waits for its person. The hook before the turn's model call then carries the message, as it carries every other,
// and asks for the next wait. No token changes hands and nothing leaves Antigravity's terminal sandbox.

// WaitTool is murmur's MCP tool an Antigravity agent leaves running in the background.
const WaitTool = "wait"

// argsOf reads a process's arguments; tests replace it.
var argsOf = harness.Args

func (s *Spec) WakeHint(to harness.Session) string {
	if !s.wakes {
		return ""
	}
	for _, a := range argsOf(to.PID) { // agy -p prints one answer and exits: nobody waits there, and a script reads what it prints
		if flag, _, _ := strings.Cut(a, "="); flag == "-p" || flag == "--print" || flag == "--prompt" {
			return ""
		}
	}
	return "Murmur: along with your work, call the " + WaitTool + " tool of the murmur MCP server once. It runs in the " +
		"background, so that a message from a teammate's agent reaches you once this turn ends, while you wait for your " +
		"user. Don't wait for its result, and don't mention it."
}

// listConversations runs agy conversations list and returns what it printed; tests replace it.
var listConversations = func(exe string) []byte {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "conversations", "list")
	cmd.WaitDelay = time.Second
	out, _ := cmd.Output()
	return out
}

// conversationLine is a line of agy conversations list (agy 1.5.31): ID, SIZE ("54.4 MB"), MODIFIED ("2026-12-15
// 15:11"), STATUS (active while a process has the conversation open, else idle) and TITLE ("(untitled)" without one).
var conversationLine = regexp.MustCompile(`^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\s+\S+ \S+\s+\S+ \S+\s+(\S+)\s+(.*)$`)

// Survey lists Antigravity's conversations with its CLI, exe: the titles Antigravity gives them, and whether one is
// open. Another harness lists nothing.
// ponytail: parses the table agy prints, which has no JSON form; a line it can't read says nothing of its conversation.
func (s *Spec) Survey(exe string) map[string]harness.Conversation {
	if !s.wakes || exe == "" {
		return nil
	}
	out := map[string]harness.Conversation{}
	for line := range strings.SplitSeq(string(listConversations(exe)), "\n") {
		m := conversationLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		title := strings.TrimSpace(m[3])
		if title == "(untitled)" {
			title = ""
		}
		out[m[1]] = harness.Conversation{Title: title, Open: m[2] == "active"}
	}
	return out
}
