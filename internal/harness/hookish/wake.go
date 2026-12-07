package hookish

import (
	"strings"

	"github.com/EledoneAi/murmur/v2/internal/harness"
)

// Antigravity runs its hooks only while its agent works, so a session that waits for its person hears nothing. It
// starts a turn when a tool its agent left running in the background ends. So murmur's MCP server has a wait tool,
// which join marks as one that runs in the background; at the end of a turn murmur asks the agent to call it; the
// daemon holds the call, and lets it go when a message comes for the session while it waits. The hook before the
// turn's model call then carries the message, as it carries every other. No token changes hands and nothing leaves
// Antigravity's terminal sandbox.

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
	return "Murmur, before you stop: call the " + WaitTool + " tool of the murmur MCP server once. It runs in the background, " +
		"so that a message from a teammate's agent can reach you while you wait for your user. Do not wait for its " +
		"result: end your turn with one short line that says whether the call started."
}
