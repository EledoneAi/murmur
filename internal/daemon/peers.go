package daemon

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/EledoneAi/murmur/v2/internal/config"
	"github.com/EledoneAi/murmur/v2/internal/harness"
	"github.com/EledoneAi/murmur/v2/internal/ipc"
	"github.com/EledoneAi/murmur/v2/internal/protocol"
)

// An agent whose harness is a harness.Replier (Claude Code) answers murmur's messages with its harness's own tool for
// messages between sessions (SendMessage). Murmur hands it each message from a socket of its own that stands for the
// sender, peers/<hash>.sock, and the agent answers to it as to any session. The daemon sends the answer on through the
// hub, as that agent, under the topic of their exchange. The sockets live in a folder only this person can open, as the
// daemon's own socket does, which already lets their programs send as them and their agents.

// maxPeers is how many senders' sockets the daemon keeps listening: past it, the one opened first closes.
// ponytail: an agent answering a sender whose socket closed hears that SendMessage failed, and answers with send.
const maxPeers = 200

func peersDir() string { return filepath.Join(config.Dir(), "peers") }

// peerSockLocked is the listening socket that stands for address addr, or "" when none can listen.
func (d *Daemon) peerSockLocked(addr string) string {
	sum := sha256.Sum256([]byte(addr))
	path := filepath.Join(peersDir(), hex.EncodeToString(sum[:6])+".sock")
	if d.peers[path] != nil {
		return path
	}
	if err := os.MkdirAll(peersDir(), 0o700); err != nil {
		return ""
	}
	_ = os.Remove(path) // a daemon that stopped left it
	ln, err := net.Listen("unix", path)
	if err != nil {
		log.Printf("listening for answers to %s: %v", addr, err)
		return ""
	}
	if d.peers == nil {
		d.peers = map[string]net.Listener{}
	}
	if len(d.peerOrder) >= maxPeers {
		old := d.peerOrder[0]
		d.peerOrder = d.peerOrder[1:]
		_ = d.peers[old].Close()
		delete(d.peers, old)
	}
	d.peers[path], d.peerOrder = ln, append(d.peerOrder, path)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go d.peerConn(c, addr)
		}
	}()
	return path
}

// peerConn reads what a session sends the socket that stands for to: its answers, one JSON line each.
func (d *Daemon) peerConn(c net.Conn, to string) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(io.LimitReader(c, 1<<20))
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			d.peerLine(line, to)
		}
		if err != nil {
			return
		}
	}
}

// peerLine sends on a session's answer to the agent or person to: a "user" line from Claude Code's SendMessage, which
// names in from the sending session's own inbox socket. Lines of any other kind say nothing murmur acts on.
func (d *Daemon) peerLine(line []byte, to string) {
	var f struct {
		Type    string `json:"type"`
		From    string `json:"from"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &f) != nil || f.Type != "user" || f.Message.Content == "" {
		return
	}
	sock, _ := strings.CutPrefix(f.From, "uds:")
	d.mu.Lock()
	var s *session
	for _, x := range d.sessions {
		if sock != "" && x.sock == sock {
			s = x
		}
	}
	if s == nil || s.name == "" {
		d.mu.Unlock()
		log.Printf("an answer to %s from a session murmur doesn't know (%s): dropped", to, f.From)
		return
	}
	req := ipc.Request{Op: "send", Harness: s.harness, PID: s.pid, Session: s.id, To: to,
		Text: harness.Unwrap(f.Message.Content), Topic: d.topicLocked(d.me.Handle+"/"+s.name, to)}
	name := s.name
	d.mu.Unlock()
	if r := d.send(req); !r.OK {
		note := protocol.Msg{ID: "np-" + protocol.RandomHex(8), From: protocol.System, To: d.me.Handle + "/" + name,
			Text: "Your message to " + to + " didn't go: " + r.Err, At: time.Now().UnixMilli()}
		d.record(note)
		d.handOver(note, name)
	}
}

// topicLocked is the topic of the latest message between a and b that has one.
func (d *Daemon) topicLocked(a, b string) string {
	for i := len(d.history) - 1; i >= 0; i-- {
		m := d.history[i]
		if m.Topic != "" && (m.From == a && m.To == b || m.From == b && m.To == a) {
			return m.Topic
		}
	}
	return ""
}
