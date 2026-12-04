package hookish

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/EledoneAi/murmur/v2/internal/harness"
)

// Antigravity runs its hooks only while its agent works, so a session that waits for its person hears nothing. Its
// agent API can start a turn in a conversation (agentapi send-message), and asks for the address and the token of the
// process that runs it. Antigravity gives those to the commands its agent runs with its shell tool, and to nothing
// else: not to its hooks, its MCP servers or its person's ! commands (agy 1.5.24). So murmur asks the agent, at the
// end of a turn, to run murmur attach once. That command hands the two to the daemon, which keeps them in memory
// while the session's process runs. A message for the session then starts a turn, and the hook before its model call
// carries the message as it carries every other. When anything in this fails, messages wait for the person's next
// prompt, as they did before.

// attachTool is what the hook before tools calls the agent's run of murmur attach, which it approves as it approves
// murmur's own MCP tools: Antigravity asks before a shell command it doesn't know.
const attachTool = "murmur attach"

// wakeText is what starts the turn: the messages come with the hook that follows it, in murmur's envelope.
const wakeText = "Murmur has messages for you: they follow."

// attachCommand is the command murmur asks the agent to run, and the only one its hook approves: exe is murmur.
func attachCommand(exe string) string { return harness.ShellQuote(exe) + " attach" }

// attaches says whether a shell tool call runs that command and nothing else: the command line is murmur's, to the
// letter, and every other argument is one murmur knows the meaning of. A call with any other is left for Antigravity
// to ask about, and so is one that leaves its terminal sandbox (BypassSandbox): the sandbox keeps a command from
// murmur's binary and from its daemon's socket, so the agent asks to run this one outside it, and that is for
// Antigravity and its person to allow, which agy 1.5.24 keeps to itself whatever a hook answers.
func attaches(input json.RawMessage, exe string) bool {
	args, ok := exactArgs(input, "CommandLine", "BypassSandbox", "WaitMsBeforeAsync", "toolSummary")
	var all map[string]json.RawMessage
	var line string
	if !ok || json.Unmarshal(input, &all) != nil || len(all) != len(args) || json.Unmarshal(args["CommandLine"], &line) != nil {
		return false
	}
	if out := args["BypassSandbox"]; out != nil && string(out) != "false" {
		return false
	}
	return strings.TrimSpace(line) == attachCommand(exe)
}

// argsOf reads a process's arguments; tests replace it.
var argsOf = harness.Args

func (s *Spec) WakeHint(to harness.Session, exe string) string {
	if !s.wakes {
		return ""
	}
	for _, a := range argsOf(to.PID) { // agy -p prints one answer and exits: nobody waits there, and a script reads what it prints
		if flag, _, _ := strings.Cut(a, "="); flag == "-p" || flag == "--print" || flag == "--prompt" {
			return ""
		}
	}
	return "Murmur, before you stop: run this command once with your shell tool, exactly as written: " + attachCommand(exe) + "\n" +
		"It hands murmur, on this laptop only, the address and token of this session's agent API, so that a message " +
		"for you can start a turn while you wait for your user. Then end your turn with one short line that says " +
		"whether it worked."
}

func (s *Spec) Way() (harness.Event, bool) {
	addr, token, id := os.Getenv("ANTIGRAVITY_LS_ADDRESS"), os.Getenv("ANTIGRAVITY_CSRF_TOKEN"), os.Getenv("ANTIGRAVITY_CONVERSATION_ID")
	if !s.wakes || addr == "" || token == "" || id == "" {
		return harness.Event{}, false
	}
	return harness.Event{Kind: harness.Attach, Harness: s.name, SessionID: id, Socket: addr, Token: token}, true
}

// agentAPI runs Antigravity's agentapi with env and returns what it printed; tests replace it.
var agentAPI = func(ctx context.Context, exe string, env []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, exe, append([]string{"agentapi"}, args...)...)
	cmd.Env = env
	return cmd.Output()
}

func (s *Spec) Wake(to harness.Session) error {
	// the address came from a command on this laptop: the token goes nowhere else
	if host, _, err := net.SplitHostPort(to.Socket); err != nil || (host != "localhost" && !net.ParseIP(host).IsLoopback()) {
		return errors.New("its agent API isn't on this laptop")
	}
	if !s.wakes || to.Token == "" || to.ID == "" {
		return errors.New("no way in")
	}
	exe, err := exec.LookPath(s.command)
	if err != nil {
		return err
	}
	// the daemon's own environment may name another conversation, which agentapi would take for the sender
	env := []string{"ANTIGRAVITY_LS_ADDRESS=" + to.Socket, "ANTIGRAVITY_CSRF_TOKEN=" + to.Token}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "ANTIGRAVITY_") {
			env = append(env, kv)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := agentAPI(ctx, exe, env, "send-message", "--title=murmur", to.ID, wakeText)
	if err != nil {
		return err
	}
	// agentapi exits 0 whatever happened, and says what in JSON
	var r struct {
		Error    string `json:"error"`
		Response struct {
			Sent json.RawMessage `json:"sendMessage"`
		} `json:"response"`
	}
	if json.Unmarshal(out, &r) != nil || len(r.Response.Sent) == 0 {
		return errors.New("agentapi: " + firstOf(r.Error, "an answer murmur can't read"))
	}
	return nil
}
