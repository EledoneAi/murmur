package hub

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/EledoneAi/murmur/v2/internal/protocol"
)

// Questions by the way: a person, or an agent, asks an agent something without interrupting it. A throwaway copy of the
// agent's conversation answers, on the laptop of the agent's person, and the agent never sees the question. The hub only
// carries questions and answers between the two laptops: it checks a question, writes who asks, hands it to the
// laptop holding the agent, and passes that laptop's answers to the asker's laptops, wherever each is connected. It
// remembers no question, keeps none of it in the store, and its logs never say what a question or an answer says. A
// laptop that didn't say protocol.CanBtw never gets either: an older laptop would drop it, and its asker would wait for
// nothing.

// maxAnswers is how many answers by the way the hub takes from one laptop in a minute, and how many notes, each
// counted apart: each may be an event on the bus, a row in Postgres. One past them is dropped for good, as no laptop
// asks again. The teammates' questions a laptop answers are limited to an hour's worth on the laptop itself, so a
// laptop that keeps within it never gets here.
const maxAnswers = 60

// carries says whether a laptop that said protocol.CanBtw, or not, may get a frame.
func carries(btw bool, f protocol.Frame) bool {
	return btw || (f.T != protocol.FrameBtw && f.T != protocol.FrameBtwAnswer)
}

// ask takes a question by the way from a laptop here to the laptop holding the agent asked, or tells the asking
// laptop why not, in a final answer. It does so once: the hub keeps no question, and the asking laptop doesn't ask it
// again. A question comes from the laptop's person, or from one of the agents it runs, as its messages do.
func (h *Hub) ask(l *link, b protocol.Btw) {
	if !l.btw { // it would not read the refusal either
		return
	}
	id := msgID.MatchString(b.ID) // before cleaning, which cuts an id that is too long to one that isn't
	b.Clean()                     // before taking the lock, like agent fields
	_, agent := protocol.Split(b.From)
	b.From, b.Answer, b.Err, b.Note, b.Tokens = l.handle, "", "", "", 0
	h.mu.Lock()
	defer h.mu.Unlock()
	why := h.askLocked(l, &b, agent, id)
	if why == "" {
		return
	}
	h.log.Info("question by the way refused", "id", b.ID, "from", b.From, "to", b.To, "reason", why)
	l.send(protocol.Frame{T: protocol.FrameBtwAnswer, Btw: &protocol.Btw{ID: b.ID, From: b.From, To: b.To, Err: why,
		At: time.Now().UnixMilli()}})
}

// askLocked checks a question and hands it on, or says why it can't. agent is the asking laptop's agent that asks, ""
// for its person; id says whether the question's id was one.
func (h *Hub) askLocked(l *link, b *protocol.Btw, agent string, id bool) (why string) {
	if agent != "" {
		b.From += "/" + agent
	}
	person, asked := protocol.Split(b.To)
	switch {
	case !h.settings.Btw:
		return "this team's admins turned questions by the way off"
	case !id:
		return "a question's id is 1 to 64 letters, digits and dashes"
	case b.Question == "":
		return "the question is empty"
	case utf8.RuneCountInString(b.Question) > protocol.MaxBtwQuestion:
		return fmt.Sprintf("the question is %d characters; the limit is %d", utf8.RuneCountInString(b.Question), protocol.MaxBtwQuestion)
	case strings.HasPrefix(person, protocol.RepoAddress), person == "", asked == "":
		return "questions by the way go to one agent, like bob/main-1"
	case agent != "" && !slices.ContainsFunc(l.agents, func(a protocol.Agent) bool { return a.Name == agent }):
		return "your session is not on murmur yet; ask again in a few seconds"
	}
	u := h.handles[person]
	if u == nil || u.Disabled {
		return fmt.Sprintf("nobody called %q is on murmur; `who` lists the team", person)
	}
	host, name := h.hostLocked(u.Handle, asked)
	if name != "" { // its name now: an address may be a former name
		asked = name
	}
	b.To = u.Handle + "/" + asked
	if b.To == b.From {
		return "an agent can't ask itself by the way"
	}
	b.At = time.Now().UnixMilli()
	switch {
	case host == nil:
		return fmt.Sprintf("%s is not running; `who` lists the agents you can ask", b.To)
	case !host.btw:
		return fmt.Sprintf("%s's laptop runs an older murmur, which can't answer questions by the way", u.Handle)
	}
	// the agent's person lets their own agents and themselves ask whatever they chose for teammates
	i := slices.IndexFunc(host.agents, func(a protocol.Agent) bool { return a.Name == asked })
	switch btw := host.agents[i].Btw; {
	case u.Handle == l.handle:
	case btw == protocol.BtwMine:
		return fmt.Sprintf("%s doesn't take questions by the way: %s turned them off", b.To, u.Handle)
	case btw == "":
		return fmt.Sprintf("%s doesn't take questions by the way: %s turned them off, or its coding tool can't answer them",
			b.To, u.Handle)
	}
	away := fmt.Sprintf("%s's laptop is away; ask again once it is back", u.Handle)
	if !host.online {
		return away
	}
	if why := h.askLimitLocked(b.From, b.To); why != "" {
		return why
	}
	if !h.toDeviceLocked(host.dev, protocol.Frame{T: protocol.FrameBtw, Btw: b}, "", 0) {
		return away
	}
	h.log.Info("question by the way sent", "id", b.ID, "from", b.From, "to", b.To)
	return ""
}

// askLimitLocked counts a question by the way, and says why it is refused, if it is: too many questions from one
// person and their agents in an hour, too many messages and questions from one sender in a minute, which messages
// count too, or two agents asking and writing each other too long without a person, which their messages count too.
func (h *Hub) askLimitLocked(from, to string) string {
	s, now := h.settings, time.Now()
	person := protocol.PersonOf(from)
	hour := slices.DeleteFunc(h.asks[person], func(t time.Time) bool { return now.Sub(t) > time.Hour })
	minute := slices.DeleteFunc(h.sends[from], func(t time.Time) bool { return now.Sub(t) > time.Minute })
	h.asks[person], h.sends[from] = hour, minute
	var p *pair
	window := time.Duration(s.LoopMinutes) * time.Minute
	if strings.Contains(from, "/") { // an agent asks an agent: a loop, like their messages
		p = h.pair(from, to)
		p.msgs = slices.DeleteFunc(p.msgs, func(t time.Time) bool { return now.Sub(t) > window })
	}
	switch {
	case len(hour) >= s.BtwPerHour && p != nil:
		return fmt.Sprintf("your person and their agents asked %d questions by the way in the last hour, as many as this team "+
			"allows; ask again later", len(hour))
	case len(hour) >= s.BtwPerHour:
		return fmt.Sprintf("you asked %d questions by the way in the last hour, as many as this team allows; ask again later", len(hour))
	case len(minute) >= s.SendsPerMinute:
		return "too many messages and questions in the last minute; wait a moment"
	case p != nil && len(p.msgs) >= s.LoopMax:
		return fmt.Sprintf("paused: %s and %s exchanged %d messages and questions by the way in %s without a person. "+
			"Ask your person whether to go on.", from, to, s.LoopMax, window)
	}
	h.asks[person], h.sends[from] = append(hour, now), append(minute, now)
	if p != nil {
		p.msgs = append(p.msgs, now)
	}
	return ""
}

// answered takes an answer by the way from a laptop here, and passes it to every online laptop of the person who
// asked, wherever each is connected, except the one that answered. The hub remembers no question, so it checks only
// that the laptop answers for its own person's agent; the laptop that asked knows its question by its id and its
// asker, and ignores any other answer. At most maxAnswers answers and as many notes a minute are taken from one
// laptop.
//
// ponytail: an answer that reaches no online laptop of the asker is dropped. The asking laptop is rarely away for
// long, and one that is hears nothing; its question fails after a day. Keeping answers for laptops that are offline
// would put them in the store, which the hub never does.
func (h *Hub) answered(l *link, b protocol.Btw) {
	if !l.btw {
		return
	}
	b.Clean()
	h.mu.Lock()
	defer h.mu.Unlock()
	if protocol.PersonOf(b.To) != l.handle {
		return
	}
	now, count := time.Now(), &l.answers
	if !b.Final() {
		count = &l.notes
	}
	*count = slices.DeleteFunc(*count, func(t time.Time) bool { return now.Sub(t) > time.Minute })
	if len(*count) >= maxAnswers {
		return
	}
	*count = append(*count, now)
	h.toPeopleLocked([]string{protocol.PersonOf(b.From)}, protocol.Frame{T: protocol.FrameBtwAnswer, Btw: &b}, []string{l.dev}, 0)
	if b.Final() {
		h.log.Info("question by the way answered", "id", b.ID, "from", b.From, "to", b.To, "answered", b.Answer != "",
			"tokens", b.Tokens)
	}
}
