package hookish

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/EledoneAi/murmur/v2/internal/harness"
)

// Antigravity runs its hooks only while its agent works, so a session that waits for its person hears nothing. It
// starts a turn when a tool its agent left running in the background ends. So murmur's MCP server has a wait tool,
// which join marks as one that runs in the background; at the end of a turn murmur asks the agent to call it; the
// daemon holds the call, and lets it go when a message comes for the session while it waits. The hook before the
// turn's model call then carries the message, as it carries every other. No token changes hands and nothing leaves
// Antigravity's terminal sandbox.
//
// Antigravity's agent API starts a turn too (agentapi send-message), with the address and the token of the process
// that runs the conversation, which it gives only to the commands its agent runs with its shell tool. murmur attach
// hands those to the daemon. murmur asked agents to run it, in 2.5.0, and stopped: with the terminal sandbox on the
// command can't reach the daemon, and Antigravity's default model won't run it outside on a hook's word, which is the
// model's to refuse. A person can still ask their agent for it; the daemon uses a way in it was handed first.

// WaitTool is murmur's MCP tool an Antigravity agent leaves running in the background.
const WaitTool = "wait"

// attachTool is what the hook before tools calls the agent's run of murmur attach, which it approves as it approves
// murmur's own MCP tools: Antigravity asks before a shell command it doesn't know.
const attachTool = "murmur attach"

// wakeText is what starts the turn: the messages come with the hook that follows it, in murmur's envelope.
const wakeText = "Murmur has messages for you: they follow."

// wakeWait is how long agentapi gets to start a turn: the daemon hands a message over while it waits.
const wakeWait = 5 * time.Second

// attachCommand is the command murmur asks the agent to run, and the only one its hook approves: exe is murmur.
func attachCommand(exe string) string { return harness.ShellQuote(exe) + " attach" }

// attaches says whether a shell tool call runs that command and nothing else, and whether it would run it outside
// Antigravity's terminal sandbox. The command line is murmur's to the letter: a shell reads a space that isn't one
// of its own as part of a word, so not even one of those may come before it. Every other argument is one murmur
// knows the meaning of.
func attaches(input json.RawMessage, exe string) (attach, outside bool) {
	args, ok := exactArgs(input, "CommandLine", "BypassSandbox", "WaitMsBeforeAsync", "toolSummary")
	var all map[string]json.RawMessage
	var line string
	if !ok || json.Unmarshal(input, &all) != nil || len(all) != len(args) || json.Unmarshal(args["CommandLine"], &line) != nil {
		return false, false
	}
	out := args["BypassSandbox"]
	return line == attachCommand(exe), out != nil && string(out) != "false"
}

// agy is Antigravity's CLI as the daemon finds it, for a way in that is one. Nothing a session's hooks said picks
// the program: a daemon that has no agy on its PATH wakes nothing.
func (s *Spec) agy(to harness.Session) (string, error) {
	if !s.wakes || !local(to.Socket) || !wayIn.MatchString(to.ID) || !wayIn.MatchString(to.Token) {
		return "", errors.New("no way in")
	}
	return exec.LookPath(s.command)
}

func (s *Spec) Ready(to harness.Session) error {
	_, err := s.agy(to)
	return err
}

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
	cmd.Env, cmd.WaitDelay = env, time.Second // the limit holds whatever a child of agy's keeps open
	return cmd.Output()
}

// wayIn are a conversation's id and a token as Antigravity writes them: what goes to agentapi as an argument can't
// pass for one of its options, and what goes in its environment is one plain word.
var wayIn = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// local says whether addr is a port of this laptop, and nothing more than that: the token goes nowhere else.
func local(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	n, perr := strconv.Atoi(port)
	return err == nil && perr == nil && n > 0 && n < 1<<16 && (host == "localhost" || net.ParseIP(host).IsLoopback())
}

func (s *Spec) Wake(to harness.Session) error {
	exe, err := s.agy(to)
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
	ctx, cancel := context.WithTimeout(context.Background(), wakeWait)
	defer cancel()
	out, err := agentAPI(ctx, exe, env, "send-message", "--title=murmur", to.ID, wakeText)
	if err != nil {
		return err
	}
	// agentapi exits 0 whatever happened, and says what in JSON. Its own words stay out of the error, which the
	// daemon logs to a file: they may name the address.
	var r struct {
		Response struct {
			Sent json.RawMessage `json:"sendMessage"`
		} `json:"response"`
	}
	if json.Unmarshal(out, &r) != nil || len(r.Response.Sent) == 0 {
		return errors.New("agentapi started no turn")
	}
	return nil
}
