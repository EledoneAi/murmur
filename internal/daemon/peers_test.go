package daemon

import (
	"encoding/json"
	"maps"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/EledoneAi/murmur/v3/internal/harness"
	"github.com/EledoneAi/murmur/v3/internal/ipc"
	"github.com/EledoneAi/murmur/v3/internal/protocol"
)

// A Claude Code session answers a teammate's agent with SendMessage, to the socket that stands for it: the answer
// leaves as that session's agent, to the teammate's agent, without the envelope, under the topic of the message it answers
// even when they talk about something else since.
func TestAnswersWithSendMessage(t *testing.T) {
	dir, err := os.MkdirTemp("", "mm") // short: unix socket paths are capped near 104 bytes
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	t.Setenv("MURMUR_HOME", dir)
	d := newDaemon("alice")
	d.state = "connecting"
	d.add(&session{harness: "claude", id: "s1", pid: os.Getpid(), name: "api-1", sock: "/tmp/cc-socks/1.sock"})
	d.history = []protocol.Msg{{ID: "m1", From: "bob/b1", To: "alice/api-1", Text: "who calls Rerun()?", Topic: "Rerun callers"},
		{ID: "m2", From: "bob/b1", To: "alice/api-1", Text: "freeze tonight?", Topic: "Release freeze"}} // another subject, since
	d.mu.Lock()
	path := d.peerSockLocked("bob/b1", "Rerun callers")
	other := d.peerSockLocked("bob/b1", "Release freeze")
	again := d.peerSockLocked("bob/b1", "Rerun callers")
	order := slices.Clone(d.peerOrder)
	d.mu.Unlock()
	if path == "" || path != again || path == other || !slices.Equal(order, []string{other, path}) { // the one used last closes last
		t.Fatalf("sockets %q, %q and %q, in order %q", path, other, again, order)
	}
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	line, _ := json.Marshal(map[string]any{"type": "user", "from": "uds:/tmp/cc-socks/1.sock", "message": map[string]string{"role": "user",
		"content": "<cross-session-message from=\"uds:/tmp/cc-socks/1.sock\" from-name=\"api 1\">\nbilling/rerun.go:88\n</cross-session-message>"}})
	_, _ = c.Write(append(line, '\n'))
	_ = c.Close()
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		d.mu.Lock()
		var got []protocol.Msg
		for _, o := range d.outbox {
			got = append(got, o.Msg)
		}
		d.mu.Unlock()
		if len(got) == 1 {
			if m := got[0]; m.From != "api-1" || m.To != "bob/b1" || m.Text != "billing/rerun.go:88" || m.Topic != "Rerun callers" {
				t.Fatalf("sent %+v", m)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the answer never left")
		}
	}
}

// An agent finds whom to talk to: who puts first the agents changing files it changes and those in its repo; its
// message to a teammate who has agents goes to them instead, unless it means the teammate, and its own person always
// gets it.
func TestAgentsTalkToAgents(t *testing.T) {
	s := ipc.Snapshot{Me: protocol.Person{Handle: "alice"}, State: "online", People: []protocol.Person{
		{Handle: "alice", Agents: []protocol.Agent{{Name: "api-1", Repo: "acme/api"}, {Name: "web-1", Repo: "acme/web"}}},
		{Handle: "bob", Agents: []protocol.Agent{{Name: "b1", Repo: "acme/api", Branch: "fix", Title: "Fix retries"}, {Name: "b2", Repo: "acme/api", Btw: protocol.BtwAuto},
			{Name: "b3", Repo: "acme/web", Aka: []string{"old-b3"}},
			{Name: "b4", Status: protocol.StatusIdle, Since: time.Now().Add(-3 * time.Hour).UnixMilli()},
			{Name: "b5", Status: protocol.StatusIdle, Since: time.Now().Add(-5 * time.Hour).UnixMilli()}}},
	}, Pairs: []protocol.Overlap{{Mine: "api-1", Other: "bob/b2", Files: []string{"retry.go"}}}}
	text := whoText(s, true, "api-1")
	want := "Closest to your work:\n  \"bob/b2\" changes files you change: retry.go\n  in your repo \"acme/api\": \"bob/b1\"\n\n"
	if !strings.HasPrefix(text, want) || !strings.Contains(text, `formerly "old-b3"`) ||
		!strings.Contains(text, "\n  idle for over two hours: \"bob/b4\", \"bob/b5\"\n") || strings.Contains(text, `"bob/b4" · idle`) {
		t.Fatalf("who says:\n%s", text)
	}
	if !strings.Contains(text, "\"bob/b1\" · idle · repo \"acme/api\" branch \"fix\" · \"Fix retries\" · takes no btw\n") ||
		!strings.Contains(text, "\"bob/b2\" · idle · repo \"acme/api\"\n") {
		t.Fatalf("who doesn't say which agents take questions by the way:\n%s", text)
	}
	if strings.HasPrefix(whoText(s, false, ""), "Closest") {
		t.Fatal("a person's who says what's closest to an agent's work")
	}
	d := newDaemon("alice")
	d.people = s.People
	for _, c := range []struct {
		req     ipc.Request
		refused bool
	}{{ipc.Request{To: "bob"}, true}, {ipc.Request{To: "bob", Person: true}, false}, {ipc.Request{To: "bob/b1"}, false},
		{ipc.Request{To: "alice"}, false}, {ipc.Request{To: "carol"}, false}} {
		req, refused := c.req, c.refused
		why := d.toTheirAgentsLocked(req)
		if (why != "") != refused || refused && !strings.Contains(why, `"bob/b1" · idle · repo "acme/api" branch "fix" · "Fix retries"`) {
			t.Errorf("%+v: %q", req, why)
		}
	}
}

// A Claude Code session needs its person while a tool call of its turn waits for its result: not once the result is
// in its transcript, nor once its turn ended, whatever notification came. x says it doesn't, until its status changes.
func TestNeedsFollowTheTranscript(t *testing.T) {
	s := &session{name: "api-1", status: protocol.StatusBusy, needs: "permission", act: harness.Activity{Turn: harness.TurnTool}}
	if a := s.agent(false); a.Needs != "permission" {
		t.Fatalf("at the prompt: %+v", a)
	}
	for _, c := range []struct {
		status, turn string
	}{{protocol.StatusBusy, harness.TurnResult}, {protocol.StatusBusy, harness.TurnReply}, {protocol.StatusIdle, harness.TurnTool},
		{protocol.StatusShell, harness.TurnUnknown}} {
		s.status, s.act.Turn = c.status, c.turn
		if a := s.agent(false); a.Needs != "" {
			t.Errorf("%s, turn %q: needs %q", c.status, c.turn, a.Needs)
		}
	}
	s.status, s.act.Turn, s.dismissed = protocol.StatusBusy, harness.TurnTool, true
	if a := s.agent(false); a.Needs != "" {
		t.Fatalf("dismissed: %+v", a)
	}
	h := &session{name: "codex-1", hooked: true, status: protocol.StatusWaiting, needs: "permission", dismissed: true}
	if a := h.agent(false); a.Needs != "" || a.Status != protocol.StatusIdle {
		t.Fatalf("a hooked session dismissed: %+v", a)
	}
}

// What Antigravity says of its conversations: a session gets the title Antigravity gave it, one whose conversation no
// process has open goes, and one at work, or one Antigravity doesn't list, stays.
func TestSurveyed(t *testing.T) {
	t.Setenv("MURMUR_HOME", t.TempDir())
	d := newDaemon("alice")
	d.loadHistory()
	defer d.hist.Close()
	for id, status := range map[string]string{"c1": protocol.StatusIdle, "c2": protocol.StatusIdle, "c3": protocol.StatusBusy, "c4": protocol.StatusIdle} {
		d.add(&session{harness: "antigravity", id: id, name: "antigravity-" + id, hooked: true, status: status})
	}
	d.surveyed("antigravity", map[string]harness.Conversation{"c1": {Title: "Fix the OCR fixtures", Open: true}, "c2": {}, "c3": {}})
	d.mu.Lock()
	defer d.mu.Unlock()
	if s := d.sessions["antigravity/c1"]; s == nil || s.title() != "Fix the OCR fixtures" {
		t.Fatalf("c1: %+v", s)
	}
	if d.sessions["antigravity/c2"] != nil || d.sessions["antigravity/c3"] == nil || d.sessions["antigravity/c4"] == nil {
		t.Fatalf("sessions left: %v", slices.Collect(maps.Keys(d.sessions)))
	}
}

// A session that ends as its process starts another, as /clear does in Copilot CLI or Gemini CLI, leaves its agent
// its name: messages to it still reach it. One another process starts, or one long after, is another agent.
func TestClearKeepsAHookedAgent(t *testing.T) {
	t.Setenv("MURMUR_HOME", t.TempDir())
	d := newDaemon("alice")
	d.loadHistory()
	defer d.hist.Close()
	hook := func(kind, id string, pid int) {
		d.onHook(harness.Event{Kind: kind, Harness: "copilot", SessionID: id, PID: pid})
	}
	name := func(id string) string {
		d.mu.Lock()
		defer d.mu.Unlock()
		if s := d.sessions["copilot/"+id]; s != nil {
			return s.name
		}
		return ""
	}
	me := os.Getpid()
	hook(harness.Start, "s1", me)
	first := name("s1")
	hook(harness.End, "s1", me)
	hook(harness.Start, "s2", me)
	if name("s2") != first || name("s1") != "" {
		t.Fatalf("after /clear: %q, was %q", name("s2"), first)
	}
	d.mu.Lock()
	was := slices.Clone(d.sessions["copilot/s2"].was)
	d.mu.Unlock()
	if !slices.Equal(was, []string{"s1"}) {
		t.Fatalf("what it was: %v", was)
	}
	hook(harness.End, "s2", me)
	d.mu.Lock()
	d.ended[0].heard = time.Now().Add(-2 * time.Minute)
	d.mu.Unlock()
	hook(harness.Start, "s3", me)
	d.mu.Lock()
	defer d.mu.Unlock()
	if s := d.sessions["copilot/s3"]; s == nil || len(s.was) != 0 {
		t.Fatalf("a session started long after took the last one's place: %+v", s)
	}
}
