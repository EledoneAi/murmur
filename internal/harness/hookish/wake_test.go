package hookish

import (
	"strings"
	"testing"

	"github.com/EledoneAi/murmur/v2/internal/harness"
)

// At the end of a turn murmur asks an Antigravity agent to call its wait, which runs in the background: not for a
// token, nor for anything outside the terminal sandbox, which its agent rightly won't do on a hook's word. It asks
// only where somebody waits: not in agy -p, which prints one answer and exits. The other harnesses of this type start
// no turn that way, and say so.
func TestAntigravityWakeHint(t *testing.T) {
	defer func(f func(int) []string) { argsOf = f }(argsOf)
	t.Setenv("PATH", t.TempDir()) // the ask needs no agy on the daemon's PATH: the agent calls a tool
	for _, c := range []struct {
		args string
		asks bool
	}{{"agy", true}, {"agy --project p --model m", true}, {"agy --prompt-interactive hi", true}, {"agy -i hi", true}, {"agy -c", true},
		{"agy -p hi", false}, {"agy --project p --print hi", false}, {"agy --prompt=hi", false}, {"agy --print=hi --output-format json", false}} {
		argsOf = func(int) []string { return strings.Fields(c.args) }
		hint := Antigravity.WakeHint(harness.Session{PID: 42})
		if asks := strings.Contains(hint, "call the wait tool of the murmur MCP server once"); asks != c.asks || (!c.asks && hint != "") {
			t.Errorf("%s: %q", c.args, hint)
		}
		for _, word := range []string{"attach", "token", "sandbox", "address", "shell"} {
			if strings.Contains(strings.ToLower(hint), word) {
				t.Errorf("%s: the ask speaks of %q: %q", c.args, word, hint)
			}
		}
	}
	argsOf = func(int) []string { return []string{"agy"} } // where Antigravity itself would be asked
	for _, s := range []*Spec{Codex, Cursor, Copilot, Gemini} {
		if s.WakeHint(harness.Session{PID: 42}) != "" || s.WakeHint(harness.Session{}) != "" {
			t.Errorf("%s has a wake hint", s.name)
		}
	}
	if Antigravity.WakeHint(harness.Session{}) == "" { // what says the harness starts a turn that way at all
		t.Error("Antigravity, asked of no session in particular")
	}
}
