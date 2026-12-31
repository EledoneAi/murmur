package claude

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/EledoneAi/murmur/v3/internal/harness"
	"github.com/EledoneAi/murmur/v3/internal/protocol"
	"github.com/EledoneAi/murmur/v3/internal/release"
)

// MinVersion is the oldest Claude Code that takes messages from other sessions through its inbox.
const MinVersion = "2.1.224"

// TooOld says whether Claude Code version v can't take murmur's messages.
func TooOld(v string) bool { return release.Older(v, MinVersion) }

type tooOld string

func (v tooOld) Error() string {
	return "it runs Claude Code " + string(v) + ", which can't take messages from other sessions; " + MinVersion + " or later can"
}

// Push hands a message to a session through its own inbox socket, the channel Claude Code uses between sessions. The
// session's own settings decide whether it is delivered, held for approval or refused.
func (Claude) Push(s harness.Session, text string) error {
	if s.Version != "" && TooOld(s.Version) {
		return tooOld(s.Version)
	}
	return Inject(s.PID, s.Socket, harness.Quote(text)) // Claude Code says the message is from another session
}

// PushFrom hands a message from another agent or person in Claude Code's envelope for messages between sessions,
// with the socket that stands for the sender as its address: the session answers it with SendMessage, as it would a
// session of its own laptop, and the message says so. A reply address Claude Code wouldn't read leaves the message as Push
// hands it, to answer with murmur's send.
func (c Claude) PushFrom(s harness.Session, m protocol.Msg, replyTo string) error {
	if !replyAddress.MatchString(replyTo) || s.Version != "" && TooOld(s.Version) {
		return c.Push(s, protocol.Prompt(m))
	}
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune("\"<>\r\n", r) {
			return -1
		}
		return r
	}, m.From)
	// a line of the message can't close the envelope, nor open one of its own
	body := strings.ReplaceAll(harness.Quote(protocol.PromptNative(m)), "cross-session-message", "cross-session message")
	return Inject(s.PID, s.Socket, fmt.Sprintf("<cross-session-message from=\"uds:%s\" from-name=\"%s\">\n%s\n</cross-session-message>", replyTo, name, body))
}

// replyAddress is a socket path Claude Code reads in an envelope's from (as 2.1.347 parses it).
var replyAddress = regexp.MustCompile(`^/[A-Za-z0-9%:_/.\-]+$`)

// Inject writes one message to the inbox socket of the session process pid runs. A session that published its peer
// key (peerProtocol 1, Claude Code 2.1.34x) gets the auth frame its peers send first: it may drop a message without.
func Inject(pid int, sock, text string) error {
	c, err := net.DialTimeout("unix", sock, 2*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	var out []byte
	if token := peerToken(pid, sock); token != "" {
		auth, _ := json.Marshal(map[string]string{"type": "auth", "token": token})
		out = append(auth, '\n')
	}
	line, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]string{"role": "user", "content": text}})
	_, err = c.Write(append(append(out, line...), '\n'))
	return err
}

// peerToken is the token a session's peers authenticate with, from the key file Claude Code writes beside its registry
// entry, only its user can read: <pid>.<sha256 of the socket's path>.key. "" when there is none.
func peerToken(pid int, sock string) string {
	var key struct {
		Token string `json:"peerToken"`
	}
	b, err := os.ReadFile(filepath.Join(RegistryDir(), fmt.Sprintf("%d.%x.key", pid, sha256.Sum256([]byte(sock)))))
	if err != nil || json.Unmarshal(b, &key) != nil {
		return ""
	}
	return key.Token
}
