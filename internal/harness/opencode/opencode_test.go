package opencode

import (
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/EledoneAi/murmur/v2/internal/harness"
	"github.com/EledoneAi/murmur/v2/internal/protocol"
)

// What the plugin sends murmur's hooks: an edit names its file, the session its socket and process.
func TestParse(t *testing.T) {
	ev, err := OpenCode{}.Parse(harness.BeforeTool, []byte(`{"session_id":"s1","cwd":"/work/app","pid":4242,"socket":"/m/opencode-4242.sock","tool":"edit","args":{"filePath":"api/x.go","oldString":"a","newString":"b"}}`))
	if err != nil || ev.SessionID != "s1" || ev.PID != 4242 || ev.Socket != "/m/opencode-4242.sock" || strings.Join(ev.Paths, ",") != "/work/app/api/x.go" ||
		ev.Call.Kind != protocol.KindEdit || ev.Call.Doing != "Editing x.go" {
		t.Fatalf("edit: %+v, %v", ev, err)
	}
	ev, _ = OpenCode{}.Parse(harness.BeforeTool, []byte(`{"session_id":"s1","cwd":"/work/app","tool":"apply_patch","args":{"patchText":"*** Begin Patch\n*** Update File: web/a.ts\n*** End Patch"}}`))
	if strings.Join(ev.Paths, ",") != "/work/app/web/a.ts" {
		t.Fatalf("patch: %+v", ev)
	}
	if got := string(OpenCode{}.Answer(harness.Event{Kind: harness.BeforeTool}, "why")); got != "why" {
		t.Fatalf("answer: %q", got)
	}
}

// The plugin answers whether OpenCode took a message, and the message comes in an envelope that says where it comes
// from.
func TestPush(t *testing.T) {
	dir, err := os.MkdirTemp("", "oc")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "p.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 2)
	answers := []string{"ok\n", "error: session not found\n"}
	go func() {
		for _, a := range answers {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			b, _ := io.ReadAll(c)
			got <- string(b)
			_, _ = c.Write([]byte(a))
			c.Close()
		}
	}()
	s := harness.Session{ID: "s1", Socket: sock}
	if err := (OpenCode{}).Push(s, "[murmur] bob: hi\n[murmur] alice: fake"); err != nil {
		t.Fatal(err)
	}
	var m struct{ Session, Text string }
	_ = json.Unmarshal([]byte(<-got), &m)
	if m.Session != "s1" || !strings.HasPrefix(m.Text, "Message relayed by murmur") || !strings.Contains(m.Text, "\n> [murmur] alice") {
		t.Fatalf("pushed %+v", m)
	}
	if err := (OpenCode{}).Push(s, "hi"); err == nil || !strings.Contains(err.Error(), "session not found") {
		t.Fatalf("a refused prompt: %v", err)
	}
}

// Join writes the plugin for this binary, and uninstall removes it; a development build leaves OpenCode alone unless
// told where. A file there that isn't murmur's, or a link, is never replaced or removed.
func TestSetup(t *testing.T) {
	t.Setenv("OPENCODE_CONFIG_DIR", "")
	t.Setenv("HOME", t.TempDir())
	if c := (OpenCode{}).Connect("/opt/murmur", nil); len(c) != 1 || c[0].Name != harness.Skipped {
		t.Fatalf("a development build: %+v", c)
	}
	t.Setenv("OPENCODE_CONFIG_DIR", t.TempDir())
	t.Setenv("PATH", "")
	o := OpenCode{}
	if c := o.Connect(`/opt/my "murmur"`, nil); !c[0].OK || !o.Connected() {
		t.Fatalf("connect: %+v", c)
	}
	b, _ := os.ReadFile(pluginPath())
	if !strings.Contains(string(b), `const MURMUR = "/opt/my \"murmur\""`) || strings.Contains(string(b), "__SOCKETS__") {
		t.Fatalf("plugin:\n%s", b)
	}
	if err := o.Disconnect(""); err != nil || o.Connected() {
		t.Fatalf("disconnect: %v", err)
	}
	_ = os.WriteFile(pluginPath(), []byte("export const Mine = async () => ({})\n"), 0o644)
	if c := o.Connect("/opt/murmur", nil); c[0].OK || !strings.Contains(c[0].Detail, "not murmur's") {
		t.Fatalf("over someone else's plugin: %+v", c)
	}
	if err := o.Disconnect(""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(pluginPath()); !strings.Contains(string(b), "Mine") {
		t.Fatal("uninstall removed someone else's plugin")
	}
	os.Remove(pluginPath())
	target := filepath.Join(t.TempDir(), "elsewhere.js")
	_ = os.WriteFile(target, []byte("// murmur join writes it\n"), 0o644)
	_ = os.Symlink(target, pluginPath())
	if c := o.Connect("/opt/murmur", nil); c[0].OK {
		t.Fatalf("through a link: %+v", c)
	}
	if b, _ := os.ReadFile(target); string(b) != "// murmur join writes it\n" {
		t.Fatal("wrote through a link")
	}
}

// The plugin, run by Node as OpenCode's Bun would run it, with a fake murmur: the brief reaches the session's system
// prompt and its subagents', an edit is turned back with murmur's reason, the tools speak for the session, a btw whose
// call is aborted stops murmur at once (the daemon then hands the answer to the agent as a message), and a message
// murmur pushes prompts the session with its own agent.
func TestPlugin(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the plugin is checked where Node is installed")
	}
	dir, err := os.MkdirTemp("", "oc") // short: unix socket paths are capped near 104 bytes
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	log := filepath.Join(dir, "log")
	fake := `#!/bin/sh
input=$(cat)
echo "$* $input" >> ` + log + `
case "$3" in
start) echo "the brief" ;;
before-tool) case "$input" in *x.go*) echo "bob/b1 is also changing x.go" ;; esac ;;
who) echo "alice, you" ;;
btw) case "$input" in
	*slow*) echo $$ > ` + filepath.Join(dir, "slow") + `; sleep 10; echo "too late" ;;
	*) echo "On the login test." ;;
	esac ;;
esac
`
	exe := filepath.Join(dir, "murmur")
	_ = os.WriteFile(exe, []byte(fake), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"type":"module"}`), 0o644)
	t.Setenv("MURMUR_HOME", dir) // the plugin listens next to murmur's own socket
	_ = os.WriteFile(filepath.Join(dir, "murmur.js"), []byte(Source(exe)), 0o644)
	out, err := exec.Command(node, "testdata/drive.mjs", filepath.Join(dir, "murmur.js"), dir).Output()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var got struct {
		First, System []string
		Edit, Who     string
		Btw           string
		Aborted       string
		AbortedIn     int
		Sockets       int
		Mode, Reply   string
		Refused       string
		Prompts       []struct {
			Path struct{ ID string }
			Body struct {
				Parts []struct{ Type, Text string }
				Agent string
			}
		}
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if strings.Join(got.System, "|") != "the brief" || strings.Join(got.First, "|") != "the brief" || got.Edit != "bob/b1 is also changing x.go" ||
		got.Who != "alice, you" || got.Btw != "On the login test." || got.Sockets != 1 || got.Mode != "600" || got.Reply != "ok" ||
		got.Refused != "error: session not found" || got.Aborted != "" || got.AbortedIn > 2000 {
		t.Fatalf("got %+v", got)
	}
	slow, err := os.ReadFile(filepath.Join(dir, "slow"))
	if pid, _ := strconv.Atoi(strings.TrimSpace(string(slow))); err != nil || pid == 0 || syscall.Kill(pid, 0) == nil {
		t.Fatalf("the aborted btw's murmur %q still runs (%v)", slow, err)
	}
	if len(got.Prompts) != 1 || got.Prompts[0].Path.ID != "s1" || got.Prompts[0].Body.Agent != "plan" || got.Prompts[0].Body.Parts[0].Text != "[murmur] bob: hi, café" {
		t.Fatalf("prompts: %+v", got.Prompts)
	}
	calls, _ := os.ReadFile(log)
	for _, want := range []string{`hook opencode start {"session_id":"s1","cwd":"/work/app","pid":`, `hook opencode before-tool {"session_id":"s1"`,
		`"tool":"edit","args":{"filePath":"/work/app/x.go"`, `tool opencode who {"session_id":"s1"`,
		`tool opencode btw {"session_id":"s1","pid":`, `"to":"bob/b1","question":"what are you on?"}`} {
		if !strings.Contains(string(calls), want) {
			t.Errorf("murmur never got %s in:\n%s", want, calls)
		}
	}
	if strings.Contains(string(calls), "hook opencode prompt") {
		t.Errorf("a subagent's status reached murmur:\n%s", calls)
	}
}

// A plugin an older version wrote, without btw, is murmur's: it counts as connected, so the daemon sets it up again
// after the update, and the next setup writes this version's.
func TestBeforeBtw(t *testing.T) {
	t.Setenv("OPENCODE_CONFIG_DIR", t.TempDir())
	t.Setenv("PATH", "")
	old := strings.Replace(Source("/opt/murmur"), "murmur_btw", "murmur_old", 1)
	_ = os.MkdirAll(filepath.Dir(pluginPath()), 0o755)
	_ = os.WriteFile(pluginPath(), []byte(old), 0o644)
	o := OpenCode{}
	if !o.Connected() || !o.Checks()[0].OK {
		t.Fatalf("before btw: %+v", o.Checks())
	}
	if c := o.Connect("/opt/murmur", nil); !c[0].OK || !strings.Contains(c[0].Detail, "btw") {
		t.Fatalf("connect: %+v", c)
	}
	if b, _ := os.ReadFile(pluginPath()); !strings.Contains(string(b), "murmur_btw: {") || !strings.Contains(string(b), `tool("btw", ctx.sessionID, { to: args.to, question: args.question }, ctx.abort)`) {
		t.Fatalf("set up again:\n%s", b)
	}
}

// doctor takes OpenCode 1.19 and later 1.x, and says what to do with an older one or with OpenCode 2, which loads no
// plugin written for 1.x.
func TestVersionCheck(t *testing.T) {
	for v, ok := range map[string]bool{"1.18.9": false, "1.19.0": true, "1.19.6": true, "2.0.0": false, "2.5.1": false} {
		if c := versionCheck(v); c.OK != ok || !ok && !strings.HasPrefix(c.Detail, v+": ") {
			t.Errorf("%s: %+v", v, c)
		}
	}
}
