package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/EledoneAi/murmur/v2/internal/bus"
	"github.com/EledoneAi/murmur/v2/internal/protocol"
	"github.com/EledoneAi/murmur/v2/internal/store"
)

// btwHub starts a hub on one instance where alice, bob and carol are on the team, each with a laptop, bob with a
// second one, and dave was removed. f changes the team's settings; logs, when set, gets the hub's log as JSON.
func btwHub(t *testing.T, f func(*Settings), logs io.Writer) (*Hub, string) {
	t.Helper()
	return btwHubOn(t, f, logs, bus.NewLocal())
}

// btwHubOn is btwHub on bus b.
func btwHubOn(t *testing.T, f func(*Settings), logs io.Writer, b bus.Bus) (*Hub, string) {
	t.Helper()
	ctx := context.Background()
	st := store.NewMemory()
	for _, u := range []store.User{{Email: "alice@x.com", Handle: "alice"}, {Email: "bob@x.com", Handle: "bob"},
		{Email: "carol@x.com", Handle: "carol"}, {Email: "dave@x.com", Handle: "dave", Disabled: true}} {
		_ = st.PutUser(ctx, u)
		_ = st.PutDevice(ctx, store.Device{ID: "d-" + u.Handle, Email: u.Email, TokenHash: hashToken("tok-" + u.Handle), Created: time.Now()})
	}
	_ = st.PutDevice(ctx, store.Device{ID: "d-bob2", Email: "bob@x.com", TokenHash: hashToken("tok-bob2"), Created: time.Now()})
	cfg := Config{Secret: []byte("0123456789abcdef"), Seed: seed(f), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if logs != nil {
		cfg.Log = slog.New(slog.NewJSONHandler(logs, nil))
	}
	h, err := New(ctx, cfg, st, b)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	srv := httptest.NewServer(h.Handler())
	t.Cleanup(srv.Close)
	return h, srv.URL
}

// carrier connects a laptop that carries questions by the way.
func carrier(t *testing.T, url, token string, agents ...protocol.Agent) *laptop {
	t.Helper()
	return connectWith(t, url, token, protocol.Frame{T: protocol.FrameHello, Protocol: protocol.Version, Host: "test", Agents: agents,
		Can: []string{protocol.CanBtw}})
}

// runs waits until hub h sees an agent running on a laptop that is online.
func runs(t *testing.T, h *Hub, handle, agent string) {
	t.Helper()
	eventually(t, handle+"/"+agent+" never ran", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		x := h.hostLocked(handle, agent)
		return x != nil && x.online
	})
}

func (l *laptop) ask(id, to, question string) {
	l.send(protocol.Frame{T: protocol.FrameBtw, Btw: &protocol.Btw{ID: id, To: to, Question: question}})
}

// reply answers question q, as the laptop of its agent's person does: b says how it stands, and names the question's
// asker and agent as the hub wrote them in it.
func (l *laptop) reply(q, b protocol.Btw) {
	b.ID, b.From, b.To = q.ID, q.From, q.To
	l.send(protocol.Frame{T: protocol.FrameBtwAnswer, Btw: &b})
}

// replyAs sends an answer exactly as b says it.
func (l *laptop) replyAs(b protocol.Btw) {
	l.send(protocol.Frame{T: protocol.FrameBtwAnswer, Btw: &b})
}

// answers counts the final answers, or the notes, by the way the laptop gets, until none comes for a moment.
func (l *laptop) answers(final bool) int {
	l.t.Helper()
	match := func(f protocol.Frame) bool { return f.T == protocol.FrameBtwAnswer && f.Btw.Final() == final }
	n := 0
	for _, f := range l.backlog {
		if match(f) {
			n++
		}
	}
	l.backlog = slices.DeleteFunc(l.backlog, match)
	for {
		select {
		case f, open := <-l.frames:
			switch {
			case !open:
				return n
			case match(f):
				n++
			default:
				l.backlog = append(l.backlog, f)
			}
		case <-time.After(300 * time.Millisecond):
			return n
		}
	}
}

// question is the next question by the way the laptop gets under id.
func (l *laptop) question(id string) protocol.Btw {
	l.t.Helper()
	return *l.expect(func(f protocol.Frame) bool { return f.T == protocol.FrameBtw && f.Btw.ID == id }).Btw
}

// answer is the next answer by the way the laptop gets under id.
func (l *laptop) answer(id string) protocol.Btw {
	l.t.Helper()
	return *l.expect(func(f protocol.Frame) bool { return f.T == protocol.FrameBtwAnswer && f.Btw.ID == id }).Btw
}

// askable waits for a roster that says how agents answer questions by the way, as pairs of an address and how: ""
// when it can't be asked.
func (l *laptop) askable(pairs ...string) {
	l.t.Helper()
	l.expect(func(f protocol.Frame) bool {
		said := map[string]string{}
		for _, p := range f.People {
			for _, a := range p.Agents {
				said[p.Handle+"/"+a.Name] = a.Btw
			}
		}
		for i := 0; i < len(pairs); i += 2 {
			if btw, ok := said[pairs[i]]; !ok || btw != pairs[i+1] {
				return false
			}
		}
		return f.T == protocol.FrameRoster
	})
}

func isBtw(f protocol.Frame) bool { return f.T == protocol.FrameBtw || f.T == protocol.FrameBtwAnswer }

// gone waits until hub h sees laptop dev go.
func gone(t *testing.T, h *Hub, dev string) {
	t.Helper()
	eventually(t, dev+" never went", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.links[dev] != nil && !h.links[dev].gone.IsZero()
	})
}

// A question by the way goes to the laptop holding the agent, saying who asks whatever the asking laptop says, and
// that laptop's answers come back to the asker, notes first, then the final one. The hub remembers nothing of the
// question: it passes an answer from the laptop of the agent's person, and one from any other laptop, or for another
// person's agent, it drops. Its logs never say what the question or the answer said.
func TestBtw(t *testing.T) {
	var logs lockedBuffer
	h, url := btwHub(t, nil, &logs)
	alice := carrier(t, url, "tok-alice", protocol.Agent{Name: "a1", Status: protocol.StatusBusy})
	bob := carrier(t, url, "tok-bob", protocol.Agent{Name: "b1", Status: protocol.StatusBusy, Btw: protocol.BtwApprove})
	carol := carrier(t, url, "tok-carol", protocol.Agent{Name: "c1", Btw: protocol.BtwApprove})
	if !slices.Equal(alice.welcome.Can, []string{protocol.CanBtw}) {
		t.Fatalf("the welcome doesn't say the hub carries questions by the way: %q", alice.welcome.Can)
	}
	runs(t, h, "carol", "c1")
	alice.askable("bob/b1", protocol.BtwApprove)

	alice.send(protocol.Frame{T: protocol.FrameBtw, Btw: &protocol.Btw{ID: "q1", From: "bob", To: " Bob/b1 ",
		Question: "what are you stuck on?", Answer: "made up"}})
	q := bob.question("q1")
	if q.From != "alice" || q.To != "bob/b1" || q.Question != "what are you stuck on?" || q.Answer != "" || q.At == 0 {
		t.Fatalf("question: %+v", q)
	}
	bob.reply(q, protocol.Btw{Note: "waits for bob"})
	if a := alice.answer("q1"); a.Note != "waits for bob" || a.Final() || a.From != "alice" || a.To != "bob/b1" {
		t.Fatalf("note: %+v", a)
	}
	bob.reply(q, protocol.Btw{Answer: "the flaky migration test", Tokens: 51200})
	if a := alice.answer("q1"); a.Answer != "the flaky migration test" || a.Tokens != 51200 || a.From != "alice" || a.To != "bob/b1" {
		t.Fatalf("answer: %+v", a)
	}

	// a laptop answers for its own person's agents only
	carol.reply(q, protocol.Btw{Answer: "not from me"})
	bob.replyAs(protocol.Btw{ID: "q1", From: "alice", To: "carol/c1", Answer: "not mine to answer"})
	alice.quiet(isBtw)
	// the hub remembers no question, so it can't tell an answer that was passed already: the asking laptop does
	bob.reply(q, protocol.Btw{Answer: "once more"})
	if a := alice.answer("q1"); a.Answer != "once more" {
		t.Fatalf("a second answer: %+v", a)
	}

	for _, text := range []string{"stuck on", "migration"} {
		if strings.Contains(logs.String(), text) {
			t.Fatalf("%q reached the logs", text)
		}
	}
	for _, event := range []string{"question by the way sent", "question by the way answered"} {
		if !strings.Contains(logs.String(), event) {
			t.Errorf("no %q in the logs", event)
		}
	}
}

// Questions the hub can't carry are refused at once, in a final answer that says why. A laptop that didn't say it
// carries questions by the way never gets one, nor a refusal. A question for an agent whose laptop is reconnecting is
// refused too, saying the laptop is away: nothing is kept for it.
func TestBtwRefused(t *testing.T) {
	h, url := btwHub(t, nil, nil)
	alice := carrier(t, url, "tok-alice", protocol.Agent{Name: "a1"})
	bob := carrier(t, url, "tok-bob", protocol.Agent{Name: "b1", Btw: protocol.BtwAuto}, protocol.Agent{Name: "b2"})
	bob2 := carrier(t, url, "tok-bob2", protocol.Agent{Name: "b3", Btw: protocol.BtwApprove})
	carol := connect(t, url, "tok-carol", protocol.Agent{Name: "c1", Btw: protocol.BtwApprove}) // an older murmur
	runs(t, h, "bob", "b2")
	runs(t, h, "bob", "b3")
	runs(t, h, "carol", "c1")
	alice.askable("bob/b1", protocol.BtwAuto, "carol/c1", "") // whatever carol's laptop says
	for _, c := range []struct{ id, to, question, want string }{
		{"a/b", "bob/b1", "hi", "1 to 64 letters, digits and dashes"},
		{strings.Repeat("f", 65), "bob/b1", "hi", "1 to 64 letters, digits and dashes"},
		{"q1", "bob/b1", " \n ", "the question is empty"},
		{"q2", "bob/b1", strings.Repeat("é", protocol.MaxBtwQuestion+1), "the question is 2001 characters; the limit is 2000"},
		{"q3", "bob", "hi", "like bob/main-1"},
		{"q4", " Repo:org/app", "hi", "like bob/main-1"},
		{"q5", "erin/e1", "hi", `nobody called "erin"`},
		{"q6", "dave/d1", "hi", `nobody called "dave"`},
		{"q7", "bob/b9", "hi", "bob/b9 is not running"},
		{"q8", "carol/c1", "hi", "carol's laptop runs an older murmur, which can't answer questions by the way"},
		{"q9", "bob/b2", "hi", "bob/b2 doesn't take questions by the way"},
	} {
		alice.ask(c.id, c.to, c.question)
		a := alice.expect(func(f protocol.Frame) bool { return f.T == protocol.FrameBtwAnswer }).Btw
		if !strings.Contains(a.Err, c.want) || a.Answer != "" || a.From != "alice" {
			t.Errorf("%.10s to %s: %+v", c.id, c.to, a)
		}
	}
	bob.quiet(isBtw)
	carol.quiet(isBtw)

	// bob asks his own agent on his other laptop, which teammates can't ask
	bob2.ask("q10", "bob/b2", "where are you?")
	if q := bob.question("q10"); q.From != "bob" {
		t.Fatalf("bob's own question: %+v", q)
	}
	// an agent whose laptop is reconnecting
	_ = bob2.c.CloseNow()
	gone(t, h, "d-bob2")
	alice.ask("q11", "bob/b3", "hi")
	if a := alice.answer("q11"); a.Err != "bob's laptop is away; ask again once it is back" || a.Note != "" {
		t.Fatalf("reconnecting: %+v", a)
	}
	// an older laptop gets nothing back
	carol.ask("q12", "bob/b1", "hi")
	carol.quiet(isBtw)
	bob.quiet(isBtw)
	bob2 = carrier(t, url, "tok-bob2", protocol.Agent{Name: "b3", Btw: protocol.BtwApprove})
	alice.ask("q13", "bob/b3", "hi")
	if q := bob2.question("q13"); q.From != "alice" || q.Question != "hi" {
		t.Fatalf("once bob's laptop is back: %+v", q)
	}
}

// An answer goes to every online laptop of the person who asked, but the laptop that answered, and to no one else: an
// older laptop never gets it, one that is offline doesn't get it later, and the hub keeps nothing for it.
func TestBtwAnswerRouting(t *testing.T) {
	h, url := btwHub(t, nil, nil)
	alice := carrier(t, url, "tok-alice")
	bob := carrier(t, url, "tok-bob")
	bob2 := carrier(t, url, "tok-bob2", protocol.Agent{Name: "b2", Btw: protocol.BtwApprove})
	carol := carrier(t, url, "tok-carol", protocol.Agent{Name: "c1", Btw: protocol.BtwAuto})
	runs(t, h, "carol", "c1")
	runs(t, h, "bob", "b2")

	// both of bob's laptops hear carol's answer; alice's doesn't
	bob.ask("q1", "carol/c1", "status?")
	q := carol.question("q1")
	carol.reply(q, protocol.Btw{Answer: "green"})
	for _, l := range []*laptop{bob, bob2} {
		if a := l.answer("q1"); a.Answer != "green" || a.From != "bob" || a.To != "carol/c1" {
			t.Fatalf("answer: %+v", a)
		}
	}
	alice.quiet(isBtw)

	// bob asks his own agent through the laptop that doesn't run it; the laptop that answers isn't told its own answer
	bob.ask("q2", "bob/b2", "where are you?")
	q = bob2.question("q2")
	bob2.reply(q, protocol.Btw{Answer: "in the migration"})
	if a := bob.answer("q2"); a.Answer != "in the migration" {
		t.Fatalf("answer to bob's other laptop: %+v", a)
	}
	bob2.quiet(isBtw)

	// an older laptop of the asker, and one that is away
	_ = bob2.c.CloseNow()
	gone(t, h, "d-bob2")
	bob.ask("q3", "carol/c1", "and now?")
	q = carol.question("q3")
	carol.reply(q, protocol.Btw{Note: "waits for carol"})
	carol.reply(q, protocol.Btw{Answer: "still green"})
	if a := bob.answer("q3"); a.Note != "waits for carol" {
		t.Fatalf("note: %+v", a)
	}
	if a := bob.answer("q3"); a.Answer != "still green" {
		t.Fatalf("answer: %+v", a)
	}
	bob2 = connect(t, url, "tok-bob2") // back, but older
	carol.reply(q, protocol.Btw{Answer: "green again"})
	bob.answer("q3")
	bob2.quiet(isBtw)

	// the asker is gone altogether: the answer is dropped, without an error
	_ = bob.c.CloseNow()
	_ = bob2.c.CloseNow()
	gone(t, h, "d-bob")
	carol.reply(q, protocol.Btw{Answer: "anybody there?"})
	carol.quiet(isBtw)
	bob = carrier(t, url, "tok-bob")
	bob.quiet(isBtw)
}

// A person asks so many questions by the way an hour, each counted with their messages in the minute too.
func TestBtwLimits(t *testing.T) {
	h, url := btwHub(t, func(s *Settings) { s.BtwPerHour, s.SendsPerMinute = 2, 3 }, nil)
	alice := carrier(t, url, "tok-alice")
	bob := carrier(t, url, "tok-bob", protocol.Agent{Name: "b1", Btw: protocol.BtwAuto})
	runs(t, h, "bob", "b1")
	send := func(id string) protocol.Frame {
		alice.send(protocol.Frame{T: protocol.FrameSend, Msg: &protocol.Msg{ID: id, To: "carol", Text: "hi"}}) // kept for her: answered at once
		return alice.expect(func(f protocol.Frame) bool { return f.T == protocol.FrameAck && f.ID == id })
	}
	send("m1")
	alice.ask("q1", "bob/b1", "first")
	bob.question("q1")
	send("m2")
	alice.ask("q2", "bob/b1", "second")
	if a := alice.answer("q2"); !strings.Contains(a.Err, "too many messages and questions in the last minute") {
		t.Fatalf("a fourth send in a minute: %+v", a)
	}
	if a := send("m3"); a.OK || !strings.Contains(a.Err, "too many messages") {
		t.Fatalf("the question wasn't counted with the messages: %+v", a)
	}
	h.mu.Lock()
	delete(h.sends, "alice") // a minute later
	h.mu.Unlock()
	alice.ask("q2", "bob/b1", "second")
	bob.question("q2")
	alice.ask("q3", "bob/b1", "third")
	if a := alice.answer("q3"); !strings.Contains(a.Err, "you asked 2 questions by the way in the last hour") {
		t.Fatalf("a third question in an hour: %+v", a)
	}
}

// A question refused because the agent's laptop is away, or because the agent can't be asked, isn't counted.
func TestBtwRefusedNotCounted(t *testing.T) {
	h, url := btwHub(t, func(s *Settings) { s.BtwPerHour = 1 }, nil)
	alice := carrier(t, url, "tok-alice")
	bob := carrier(t, url, "tok-bob", protocol.Agent{Name: "b1", Btw: protocol.BtwApprove}, protocol.Agent{Name: "b2", Btw: protocol.BtwMine})
	runs(t, h, "bob", "b2")
	alice.ask("q1", "bob/b2", "hi")
	if a := alice.answer("q1"); !strings.Contains(a.Err, "doesn't take questions by the way") {
		t.Fatalf("mine: %+v", a)
	}
	_ = bob.c.CloseNow()
	gone(t, h, "d-bob")
	alice.ask("q2", "bob/b1", "hi")
	if a := alice.answer("q2"); !strings.Contains(a.Err, "laptop is away") {
		t.Fatalf("away: %+v", a)
	}
	bob = carrier(t, url, "tok-bob", protocol.Agent{Name: "b1", Btw: protocol.BtwApprove})
	runs(t, h, "bob", "b1")
	alice.ask("q3", "bob/b1", "hi")
	bob.question("q3")
}

// The team's admins turn questions by the way off and on: laptops hear it in a new welcome, and the hub refuses
// questions while they are off.
func TestBtwSwitch(t *testing.T) {
	h, url := btwHub(t, func(s *Settings) { s.Btw = false }, nil)
	alice := carrier(t, url, "tok-alice")
	bob := carrier(t, url, "tok-bob", protocol.Agent{Name: "b1", Btw: protocol.BtwAuto})
	if alice.welcome.Can != nil {
		t.Fatalf("the welcome says the hub carries questions by the way: %q", alice.welcome.Can)
	}
	runs(t, h, "bob", "b1")
	alice.askable("bob/b1", "")
	alice.ask("q1", "bob/b1", "hi")
	if a := alice.answer("q1"); !strings.Contains(a.Err, "this team's admins turned questions by the way off") {
		t.Fatalf("off: %+v", a)
	}
	bob.quiet(isBtw)
	s := h.Settings()
	s.Btw = true
	if err := h.SaveSettings(context.Background(), s, "alice"); err != nil {
		t.Fatal(err)
	}
	if w := bob.expect(func(f protocol.Frame) bool { return f.T == protocol.FrameWelcome }); !slices.Equal(w.Can, []string{protocol.CanBtw}) {
		t.Fatalf("welcome once on: %q", w.Can)
	}
	alice.askable("bob/b1", protocol.BtwAuto)
	alice.ask("q2", "bob/b1", "hi")
	bob.question("q2")
}

// seen waits until hub h knows laptop dev is online on another instance.
func seen(t *testing.T, h *Hub, dev string) {
	t.Helper()
	eventually(t, dev+" never showed on the other instance", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		p := h.remote[dev]
		return p != nil && p.Online
	})
}

// Two instances carry questions by the way as one hub: a question goes to the agent's laptop on the other instance
// and its answers come back, to wherever the asker's laptop is connected then; an older laptop there is never asked;
// either laptop can move to the other instance while a question waits.
func TestBtwAcrossInstances(t *testing.T) {
	one, two := twoInstances(t)
	alice := carrier(t, one.url, "tok-alice")
	bob := carrier(t, two.url, "tok-bob", protocol.Agent{Name: "b1", Btw: protocol.BtwApprove})
	carol := connect(t, two.url, "tok-carol", protocol.Agent{Name: "c1", Btw: protocol.BtwApprove}) // an older murmur
	runs(t, one.h, "bob", "b1")
	runs(t, one.h, "carol", "c1")
	alice.askable("bob/b1", protocol.BtwApprove, "carol/c1", "")

	alice.ask("q1", "bob/b1", "what are you stuck on?")
	q := bob.question("q1")
	if q.From != "alice" || q.To != "bob/b1" {
		t.Fatalf("question: %+v", q)
	}
	bob.reply(q, protocol.Btw{Note: "waits for bob"})
	if a := alice.answer("q1"); a.Note != "waits for bob" {
		t.Fatalf("note: %+v", a)
	}
	bob.reply(q, protocol.Btw{Answer: "the flaky test", Tokens: 9000})
	if a := alice.answer("q1"); a.Answer != "the flaky test" || a.Tokens != 9000 || a.From != "alice" {
		t.Fatalf("answer: %+v", a)
	}

	alice.ask("q2", "carol/c1", "hi")
	if a := alice.answer("q2"); !strings.Contains(a.Err, "older murmur") {
		t.Fatalf("an older laptop on the other instance: %+v", a)
	}
	carol.quiet(isBtw)

	_ = carol.c.CloseNow() // carol updates
	carol = carrier(t, two.url, "tok-carol", protocol.Agent{Name: "c1", Btw: protocol.BtwApprove})
	alice.ask("q3", "bob/b1", "and now?")
	q = bob.question("q3")
	carol.reply(q, protocol.Btw{Answer: "not from me"})
	alice.quiet(isBtw)

	_ = alice.c.CloseNow() // alice's laptop moves to the other instance while q3 waits
	alice = carrier(t, two.url, "tok-alice")
	seen(t, one.h, "d-alice")
	bob.reply(q, protocol.Btw{Answer: "rebasing"})
	if a := alice.answer("q3"); a.Answer != "rebasing" {
		t.Fatalf("answer on the other instance: %+v", a)
	}

	alice.ask("q4", "bob/b1", "done yet?")
	q = bob.question("q4")
	_ = bob.c.CloseNow()
	bob = carrier(t, one.url, "tok-bob", protocol.Agent{Name: "b1", Btw: protocol.BtwApprove})
	bob.reply(q, protocol.Btw{Answer: "yes"})
	if a := alice.answer("q4"); a.Answer != "yes" || a.To != "bob/b1" {
		t.Fatalf("answer from the instance bob moved to: %+v", a)
	}
}

// A hub whose settings were stored before questions by the way carries them, at the default limit.
func TestBtwSettingsStoredBefore(t *testing.T) {
	st := store.NewMemory()
	var old map[string]any
	_ = json.Unmarshal(mustJSON(seed(nil)), &old)
	delete(old, "btw")
	delete(old, "btw_per_hour")
	_ = st.Put(context.Background(), settingsKey, mustJSON(old))
	h, err := newHub(t, Config{Secret: []byte("0123456789abcdef")}, st)
	if err != nil {
		t.Fatal(err)
	}
	if s := h.Settings(); !s.Btw || s.BtwPerHour != 30 {
		t.Fatalf("settings: %+v", s)
	}
}

// An agent asks: its laptop names it, and the hub writes its person, whatever the laptop says of them. Only an agent
// the laptop runs can ask; the answer comes back to its laptop, for the agent. An agent can't ask itself.
func TestBtwFromAnAgent(t *testing.T) {
	h, url := btwHub(t, nil, nil)
	alice := carrier(t, url, "tok-alice", protocol.Agent{Name: "a1"})
	bob := carrier(t, url, "tok-bob", protocol.Agent{Name: "b1", Btw: protocol.BtwApprove})
	runs(t, h, "bob", "b1")
	runs(t, h, "alice", "a1")
	var q0 protocol.Btw
	for i, from := range []string{"alice/a1", "bob/a1"} {
		id := fmt.Sprint("q", i)
		alice.send(protocol.Frame{T: protocol.FrameBtw, Btw: &protocol.Btw{ID: id, From: from, To: "bob/b1", Question: "which port?"}})
		q := bob.question(id)
		if q.From != "alice/a1" || q.To != "bob/b1" {
			t.Fatalf("from %q: %+v", from, q)
		}
		if i == 0 {
			q0 = q
		}
	}
	bob.reply(q0, protocol.Btw{Answer: "8080"})
	if a := alice.answer("q0"); a.Answer != "8080" || a.From != "alice/a1" || a.To != "bob/b1" {
		t.Fatalf("answer: %+v", a)
	}
	for _, c := range []struct{ id, from, to, want string }{
		{"q5", "alice/ghost", "bob/b1", "your session is not on murmur yet; ask again in a few seconds"},
		{"q6", "alice/a1", "alice/a1", "an agent can't ask itself by the way"},
	} {
		alice.send(protocol.Frame{T: protocol.FrameBtw, Btw: &protocol.Btw{ID: c.id, From: c.from, To: c.to, Question: "which port?"}})
		if a := alice.answer(c.id); !strings.Contains(a.Err, c.want) {
			t.Errorf("%s from %q: %+v", c.id, c.from, a)
		}
	}
	bob.quiet(isBtw)
}

// A person and their agents share the hour's questions by the way: more agents don't ask more. Questions between two
// agents count with their messages against loops, both ways, and a person's questions don't.
func TestBtwAgentLimits(t *testing.T) {
	h, url := btwHub(t, func(s *Settings) { s.BtwPerHour, s.LoopMax = 3, 3 }, nil)
	alice := carrier(t, url, "tok-alice", protocol.Agent{Name: "a1"}, protocol.Agent{Name: "a2"}, protocol.Agent{Name: "a3"})
	bob := carrier(t, url, "tok-bob", protocol.Agent{Name: "b1", Btw: protocol.BtwAuto}, protocol.Agent{Name: "b2", Btw: protocol.BtwAuto})
	runs(t, h, "bob", "b2")
	runs(t, h, "alice", "a3")
	ask := func(id, from, to string) {
		alice.send(protocol.Frame{T: protocol.FrameBtw, Btw: &protocol.Btw{ID: id, From: from, To: to, Question: "status?"}})
	}
	ask("q1", "", "bob/b1")
	bob.question("q1")
	ask("q2", "alice/a1", "bob/b1")
	bob.question("q2")
	ask("q3", "alice/a2", "bob/b2")
	bob.question("q3")
	ask("q4", "alice/a3", "bob/b1")
	if a := alice.answer("q4"); !strings.Contains(a.Err, "your person and their agents asked 3 questions by the way in the last hour") {
		t.Fatalf("a fourth question from alice's agents: %+v", a)
	}
	ask("q5", "", "bob/b1")
	if a := alice.answer("q5"); !strings.Contains(a.Err, "you asked 3 questions by the way in the last hour") {
		t.Fatalf("a fourth question from alice: %+v", a)
	}

	h.mu.Lock()
	delete(h.asks, "alice") // an hour later
	h.mu.Unlock()
	// a1 and b1: a question, then a message each way, makes three
	bob.send(protocol.Frame{T: protocol.FrameSend, Msg: &protocol.Msg{ID: "m1", From: "b1", To: "alice/a1", Text: "on it"}})
	alice.expect(func(f protocol.Frame) bool { return f.T == protocol.FrameMsg && f.Msg.ID == "m1" })
	alice.send(protocol.Frame{T: protocol.FrameSend, Msg: &protocol.Msg{ID: "m2", From: "a1", To: "bob/b1", Text: "thanks"}})
	bob.expect(func(f protocol.Frame) bool { return f.T == protocol.FrameMsg && f.Msg.ID == "m2" })
	ask("q6", "alice/a1", "bob/b1")
	if a := alice.answer("q6"); !strings.Contains(a.Err, "paused: alice/a1 and bob/b1 exchanged 3 messages and questions by the way") ||
		!strings.Contains(a.Err, "Ask your person whether to go on.") {
		t.Fatalf("a question past the loop limit: %+v", a)
	}
	alice.send(protocol.Frame{T: protocol.FrameSend, Msg: &protocol.Msg{ID: "m3", From: "a1", To: "bob/b1", Text: "and now?"}})
	if a := alice.expect(func(f protocol.Frame) bool { return f.T == protocol.FrameAck && f.ID == "m3" }); a.OK || !strings.Contains(a.Err, "paused") {
		t.Fatalf("a message past the loop limit: %+v", a)
	}
	ask("q7", "", "bob/b1") // alice herself isn't in a loop
	bob.question("q7")
	ask("q8", "alice/a2", "bob/b1") // nor is a2
	bob.question("q8")
}

// An agent whose person turned teammates' questions off says mine: teammates and their agents are refused, saying so,
// while its person and their agents, from any of their laptops, still ask it. A laptop that doesn't carry questions,
// and a hub whose admins turned them off, show it as one nobody can ask.
func TestBtwMine(t *testing.T) {
	h, url := btwHub(t, nil, nil)
	alice := carrier(t, url, "tok-alice", protocol.Agent{Name: "a1"})
	bob := carrier(t, url, "tok-bob", protocol.Agent{Name: "b1", Btw: protocol.BtwMine})
	bob2 := carrier(t, url, "tok-bob2", protocol.Agent{Name: "b2"})
	connect(t, url, "tok-carol", protocol.Agent{Name: "c1", Btw: protocol.BtwMine}) // an older murmur
	runs(t, h, "alice", "a1")
	runs(t, h, "bob", "b2")
	runs(t, h, "carol", "c1")
	alice.askable("bob/b1", protocol.BtwMine, "carol/c1", "")
	for _, from := range []string{"", "alice/a1"} {
		id := "q-" + strings.ReplaceAll(from, "/", "-")
		alice.send(protocol.Frame{T: protocol.FrameBtw, Btw: &protocol.Btw{ID: id, From: from, To: "bob/b1", Question: "hi"}})
		if a := alice.answer(id); a.Err != "bob/b1 doesn't take questions by the way: bob turned them off" {
			t.Errorf("from %q: %+v", from, a)
		}
	}
	bob.quiet(isBtw)
	for _, from := range []string{"", "bob/b2"} { // bob, and his agent, on his other laptop
		id := "q-" + strings.ReplaceAll(from, "/", "-") + "-bob"
		bob2.send(protocol.Frame{T: protocol.FrameBtw, Btw: &protocol.Btw{ID: id, From: from, To: "bob/b1", Question: "where are you?"}})
		if q := bob.question(id); q.From != cmp.Or(from, "bob") {
			t.Errorf("from %q: %+v", from, q)
		}
	}
	s := h.Settings()
	s.Btw = false
	if err := h.SaveSettings(context.Background(), s, "alice"); err != nil {
		t.Fatal(err)
	}
	alice.askable("bob/b1", "")
}

// The hub takes at most maxAnswers final answers a minute from one laptop, and as many notes, each counted apart: the
// notes a laptop sends never crowd out its final answers.
func TestBtwAnswerLimit(t *testing.T) {
	h, url := btwHub(t, nil, nil)
	alice := carrier(t, url, "tok-alice")
	bob := carrier(t, url, "tok-bob", protocol.Agent{Name: "b1", Btw: protocol.BtwApprove})
	runs(t, h, "bob", "b1")
	for i := range maxAnswers + 10 {
		bob.replyAs(protocol.Btw{ID: fmt.Sprint("n", i), From: "alice", To: "bob/b1", Note: "waits for bob"})
	}
	for i := range maxAnswers + 10 {
		bob.replyAs(protocol.Btw{ID: fmt.Sprint("a", i), From: "alice", To: "bob/b1", Answer: "a"})
	}
	if n := alice.answers(false); n != maxAnswers {
		t.Fatalf("%d notes passed in a minute", n)
	}
	if n := alice.answers(true); n != maxAnswers {
		t.Fatalf("%d final answers passed in a minute", n)
	}
}
