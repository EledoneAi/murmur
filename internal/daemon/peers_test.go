package daemon

import (
	"encoding/json"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/EledoneAi/murmur/v2/internal/harness"
	"github.com/EledoneAi/murmur/v2/internal/ipc"
	"github.com/EledoneAi/murmur/v2/internal/protocol"
)

// A Claude Code session answers a teammate's agent with SendMessage, to the socket that stands for it: the answer
// leaves as that session's agent, to the teammate's agent, under their exchange's topic, without the envelope.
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
	d.history = []protocol.Msg{{ID: "m1", From: "bob/b1", To: "alice/api-1", Text: "who calls Rerun()?", Topic: "Rerun callers"}}
	d.mu.Lock()
	path := d.peerSockLocked("bob/b1")
	again := d.peerSockLocked("bob/b1")
	d.mu.Unlock()
	if path == "" || path != again {
		t.Fatalf("sockets %q and %q", path, again)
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
		{Handle: "bob", Agents: []protocol.Agent{{Name: "b1", Repo: "acme/api", Branch: "fix", Title: "Fix retries"}, {Name: "b2", Repo: "acme/api"},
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
