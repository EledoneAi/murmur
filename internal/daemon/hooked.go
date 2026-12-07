package daemon

import (
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/EledoneAi/murmur/v2/internal/harness"
	"github.com/EledoneAi/murmur/v2/internal/ipc"
	"github.com/EledoneAi/murmur/v2/internal/protocol"
	"github.com/EledoneAi/murmur/v2/internal/setup"
)

// Most harnesses keep no registry of live sessions, and murmur can't hand their sessions a message while they run.
// For those, the daemon learns each session from its hooks: the first hook names it, a prompt or a tool call means it
// works, the end of its turn that it waits, and it goes when it ends or its process does. Messages for it wait in a
// queue and leave with the answer to its next hook that can carry them: after a tool call, at the end of a turn
// (which the agent then continues), or with its person's next prompt. An idle agent gets them only when it works
// again.

// hookedTTL is how long a session learned from hooks lasts without one. Codex runs its sessions in a background
// server that outlives them, so a closed one may never say it ended; one that comes back gets its name again.
const hookedTTL = 12 * time.Hour

// hookedSession is a session learned from hooks, as the history keeps it: a restarted daemon knows it again, under
// the same name, while its process runs.
type hookedSession struct {
	Harness string `json:"harness"`
	ID      string `json:"id"`
	PID     int    `json:"pid"`
	Started string `json:"started,omitempty"` // when its process started: a pid given to another process since doesn't match
	Name    string `json:"name"`
	Cwd     string `json:"cwd,omitempty"`
}

// hookedLocked takes in what a hook says of its session.
func (d *Daemon) hookedLocked(ev harness.Event) {
	key := harness.Key(ev.Harness, ev.SessionID)
	s := d.sessions[key]
	if ev.Kind == harness.End {
		if s != nil {
			d.removeLocked(key)
		}
		return
	}
	fresh := s == nil
	if fresh {
		if ev.PID <= 1 {
			return // a hook that couldn't find its harness: a session without a process would never go
		}
		s = &session{harness: ev.Harness, id: ev.SessionID, pid: ev.PID, started: harness.StartTime(ev.PID), cwd: ev.Cwd,
			app: ev.Harness, hooked: true, status: protocol.StatusIdle, since: time.Now().UnixMilli()}
		s.proc = s.started
		s.name = d.nameLocked(ev.Harness, d.names[key])
		if s.name != d.names[key] { // a name another session had: the notes held for that one aren't for this one
			d.unholdLocked(s.name)
		}
		d.sessions[key] = s
		if d.names != nil {
			d.names[key] = s.name
		}
	}
	s.heard, s.woke = time.Now(), time.Time{}
	if ev.Title != "" {
		s.act.Title = ev.Title
	}
	moved := ev.PID > 1 && ev.PID != s.pid
	if moved {
		s.pid, s.started = ev.PID, harness.StartTime(ev.PID) // the same conversation, resumed in another process
		s.proc = s.started
		if s.token != "" { // the way to wake it was the other process's
			s.sock, s.token = "", ""
		}
	}
	if ev.Cwd != "" && ev.Cwd != s.cwd {
		s.cwd, moved = ev.Cwd, true
	}
	if fresh || moved {
		d.appendHistory(histLine{Hooked: s.hookedLine()})
	}
	if ev.Version != "" {
		s.version = ev.Version
	}
	if ev.Socket != "" && s.token == "" { // a way in is replaced whole, by the command that hands one over
		s.sock = ev.Socket
	}
	status := s.status
	switch ev.Kind {
	case harness.Prompt, harness.BeforeTool, harness.AfterTool:
		status, s.rested = protocol.StatusBusy, false
		if ev.Kind == harness.BeforeTool && ev.Needs != "" { // a tool call its harness asks its person about first
			status = protocol.StatusWaiting
		}
	case harness.Stop:
		// a stop that carries is one the model chose with nothing still running: after an error, its step limit or
		// its person's stop, the session waits for its person, and no message starts a turn in it
		s.rested = ev.Carries || ev.Rested
		if !ev.Carries || len(d.queued[key]) == 0 { // otherwise the messages it is about to take keep it working
			status = protocol.StatusIdle
		}
	case harness.Needs:
		if ev.Needs != "" {
			status = protocol.StatusWaiting
		}
	}
	if ev.Call != nil {
		s.act.Called(*ev.Call)
	}
	changed := status != s.status
	if changed {
		d.statusLocked(s, status, time.Now().UnixMilli())
	}
	if ev.Needs != "" && (ev.Kind == harness.Needs || ev.Kind == harness.BeforeTool) {
		s.needs = ev.Needs
	}
	if fresh || changed || moved {
		d.gitLocked(s)
	}
	d.changed()
}

// nameLocked names a new session of a harness that doesn't name its own: the name it had before, when no agent took
// it since, or codex-1, codex-2… The number is the first that none of this person's agents uses, on this laptop or
// another.
func (d *Daemon) nameLocked(h, before string) string {
	used := map[string]bool{}
	for _, s := range d.sessions {
		used[s.name] = true
	}
	for _, p := range d.people {
		if p.Handle == d.me.Handle {
			for _, a := range p.Agents {
				used[a.Name] = true
			}
		}
	}
	if before != "" && !used[before] {
		return before
	}
	for n := 1; ; n++ {
		if name := h + "-" + strconv.Itoa(n); !used[name] {
			return name
		}
	}
}

// hookedLine is the session as the history keeps it.
func (s *session) hookedLine() *hookedSession {
	return &hookedSession{Harness: s.harness, ID: s.id, PID: s.pid, Started: s.started, Name: s.name, Cwd: s.cwd}
}

// running says whether a session's process still runs: the same pid, started at the same time.
func (s *session) running() bool {
	return harness.Alive(s.pid) && (s.started == "" || harness.StartTime(s.pid) == s.started)
}

// restoreLocked takes back the sessions the history learned from hooks whose processes still run.
func (d *Daemon) restoreLocked(sessions map[string]hookedSession) {
	for key, h := range sessions {
		s := &session{harness: h.Harness, id: h.ID, pid: h.PID, started: h.Started, proc: h.Started, name: h.Name, cwd: h.Cwd,
			app: h.Harness, hooked: true, status: protocol.StatusIdle, since: time.Now().UnixMilli(), heard: time.Now()}
		if d.sessions[key] != nil || !s.running() {
			continue
		}
		d.sessions[key] = s
		d.gitLocked(s)
	}
}

// maxAsks is how many times running murmur asks an agent to wait and no wait comes: an agent that won't isn't asked
// at the end of every turn for good.
const maxAsks = 3

// askWay is what murmur says at the end of a turn to a session it can't start a turn in: it asks its agent to call
// murmur's wait (see harness.Waker). It asks a session that holds no wait and that no message waits for, which gets
// those; never twice running, were an agent to end its turn again without calling it; and maxAsks times at most
// without a wait. The session stays idle until a hook of the turn that follows is heard: an answer the harness
// didn't read leaves no session shown at work.
func (d *Daemon) askWay(key string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.sessions[key]
	if s == nil || !s.hooked || s.token != "" || s.wait != nil || s.asks >= maxAsks || d.waker == nil {
		return ""
	}
	if s.asked { // the turn murmur's question continued ended without a wait
		s.asked = false
		return ""
	}
	w, ok := setup.Harness(s.harness).(harness.Waker)
	if !ok {
		return ""
	}
	hint := w.WakeHint(s.listed())
	if hint != "" {
		s.asked = true
		s.asks++
	}
	return hint
}

// waitFor holds an agent's wait call (see harness.Waker) until a message comes for its session while it waits for its
// person, or until the call is gone. It answers OK when the agent should go on, an error when its harness starts no
// turn that way, and nothing at all for a session the daemon doesn't know yet, whose tool then asks again.
func (d *Daemon) waitFor(req ipc.Request, gone <-chan struct{}) ipc.Reply {
	d.mu.Lock()
	s := d.senderLocked(req)
	if s == nil || !s.hooked {
		d.mu.Unlock()
		return ipc.Reply{}
	}
	if w, ok := setup.Harness(s.harness).(harness.Waker); !ok || w.WakeHint(harness.Session{}) == "" {
		d.mu.Unlock()
		return ipc.Reply{Err: "wait is for a coding tool that starts a turn when it returns: this one takes messages as they come"}
	}
	if s.wait == nil {
		s.wait = make(chan struct{})
	}
	held, key := s.wait, harness.Key(s.harness, s.id)
	s.waiters++
	s.asked, s.asks = false, 0
	late := len(d.queued[key]) > 0 // what came while no wait was held, for a session that waits for its person
	d.mu.Unlock()
	if late {
		d.wake(key)
	}
	select {
	case <-held:
		return ipc.Reply{OK: true, Text: "Murmur has messages for you: they follow."}
	case <-gone:
		d.mu.Lock()
		if s.wait == held {
			if s.waiters--; s.waiters <= 0 {
				s.wait, s.waiters = nil, 0
			}
		}
		d.mu.Unlock()
		return ipc.Reply{}
	}
}

// wokeFor is how long a turn murmur started in a session may take to show in its hooks. Until then another message
// for the session starts no second one; after it, the turn never came, and a way in is forgotten.
const wokeFor = 30 * time.Second

// wake starts a turn in a session that waits for its person and whose last turn its model ended itself: it lets go
// the wait its agent holds, or else calls the agent API it was handed the way into (see harness.Waker). The hook
// before the turn's model call then carries what waits for the session. It says whether a turn is on its way. A way
// in that fails, or whose turn no hook follows (the person turned murmur's hooks off, or left that conversation), is
// forgotten: the session's messages wait for its person's next prompt.
func (d *Daemon) wake(key string) bool {
	d.mu.Lock()
	s := d.sessions[key]
	if s == nil || s.status == protocol.StatusBusy || !s.rested {
		d.mu.Unlock()
		return false
	}
	if !s.woke.IsZero() {
		on := time.Since(s.woke) < wokeFor
		if !on {
			d.forgetWayLocked(s)
		}
		d.mu.Unlock()
		return on
	}
	if s.wait != nil {
		close(s.wait)
		s.wait, s.waiters, s.woke = nil, 0, time.Now()
		d.mu.Unlock()
		return true
	}
	w, ok := setup.Harness(s.harness).(harness.Waker)
	if !ok || s.token == "" || d.waker == nil {
		d.mu.Unlock()
		return false
	}
	s.woke = time.Now()
	to, run := s.listed(), d.waker
	d.mu.Unlock()
	err := run(w, to)
	if err == nil {
		return true
	}
	log.Printf("could not wake %s, whose messages wait for its next prompt: %v", to.Name, err)
	d.mu.Lock()
	if s := d.sessions[key]; s != nil && s.token == to.Token {
		d.forgetWayLocked(s)
	}
	d.mu.Unlock()
	return false
}

// forgetWayLocked drops a session's way in.
func (d *Daemon) forgetWayLocked(s *session) {
	s.sock, s.token, s.woke = "", "", time.Time{}
}

// queueLocked keeps a message for a session murmur can't push to.
func (d *Daemon) queueLocked(s *session, m protocol.Msg) {
	key := s.key()
	if slices.ContainsFunc(d.queued[key], func(h heldMsg) bool { return h.Msg.ID == m.ID }) {
		return
	}
	h := heldMsg{Agent: key, Msg: m, At: time.Now()}
	d.queued[key] = append(d.queued[key], h)
	d.appendHistory(histLine{Queued: &h})
}

// maxDelivery is about how much of the queue one hook's answer carries: the first message whatever its size, then
// more while they fit. The rest waits for the next hook. Codex moves a long context out of the conversation.
const maxDelivery = 8 << 10

// inflight are messages a hook's answer carries, until the hook says it printed them.
type inflight struct {
	key  string
	msgs []heldMsg
}

// take gives a hook's answer what waits for its session, each message in its own envelope, and a token: the
// messages leave the queue when settle says the hook printed them, and go back to it otherwise.
func (d *Daemon) take(key string) (string, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var parts []string
	n, size := 0, 0
	for _, h := range d.queued[key] {
		text := harness.Envelope(protocol.Prompt(h.Msg))
		if n > 0 && size+len(text) > maxDelivery {
			break
		}
		parts, size, n = append(parts, text), size+len(text), n+1
	}
	if n == 0 {
		return "", ""
	}
	token := protocol.RandomHex(8)
	if d.inflight == nil {
		d.inflight = map[string]inflight{}
	}
	d.inflight[token] = inflight{key, slices.Clone(d.queued[key][:n])}
	if d.queued[key] = d.queued[key][n:]; len(d.queued[key]) == 0 {
		delete(d.queued, key)
	}
	return strings.Join(parts, "\n\n"), token
}

// settle ends a delivery: the messages leave for good when the hook printed them, and wait again otherwise.
func (d *Daemon) settle(token string, printed bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f, ok := d.inflight[token]
	if !ok {
		return
	}
	delete(d.inflight, token)
	if !printed { // back in the order they came, among those queued or printed since
		d.queued[f.key] = append(f.msgs, d.queued[f.key]...)
		slices.SortStableFunc(d.queued[f.key], func(a, b heldMsg) int { return a.At.Compare(b.At) })
		if d.sessions[f.key] == nil { // it ended meanwhile
			d.unreadLocked(f.key)
		}
		return
	}
	for _, h := range f.msgs {
		d.appendHistory(histLine{Took: &took{f.key, h.Msg.ID}})
	}
}

// unreadLocked drops what waits for a session that is gone, for good, and tells each sender their message wasn't
// read: once the daemon runs, so a start, which may find several, is over first. Murmur's notes have no sender to
// tell, and neither has a late answer by the way: the agent it names as its sender never saw the question, which this
// note would quote to it.
func (d *Daemon) unreadLocked(key string) {
	for _, h := range d.queued[key] {
		d.appendHistory(histLine{Took: &took{key, h.Msg.ID}})
		if m := h.Msg; m.From != protocol.System && !late(m) {
			first, _, _ := strings.Cut(strings.TrimSpace(m.Text), "\n")
			d.notices = append(d.notices, ipc.Request{To: m.From, Text: fmt.Sprintf("%s closed before it read your message (%q).", m.To, protocol.Cut(first, 80))})
		}
	}
	delete(d.queued, key)
	if d.running && len(d.notices) > 0 {
		go d.sendNotices()
	}
}

// sendNotices sends the notices waiting, as this person.
func (d *Daemon) sendNotices() {
	d.mu.Lock()
	notices := d.notices
	d.notices = nil
	d.mu.Unlock()
	for _, n := range notices {
		d.send(n)
	}
}
