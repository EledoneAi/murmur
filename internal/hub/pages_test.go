package hub

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/EledoneAi/murmur/v3/internal/protocol"
	"github.com/EledoneAi/murmur/v3/internal/store"
)

// quiet fails when a laptop gets a frame ok accepts within a moment.
func (l *laptop) quiet(ok func(protocol.Frame) bool) {
	l.t.Helper()
	deadline := time.After(200 * time.Millisecond)
	for {
		select {
		case f, open := <-l.frames:
			if open && ok(f) {
				l.t.Fatalf("unexpected frame: %+v", f)
			}
			l.backlog = append(l.backlog, f)
		case <-deadline:
			if slices.ContainsFunc(l.backlog, ok) {
				l.t.Fatal("unexpected frame")
			}
			return
		}
	}
}

// eventually fails unless ok holds within a few seconds.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}

// Signed-out visitors get the sign-in page, which brings them back to the page they asked for; what the pages ask the
// hub for refuses them.
func TestPagesAreForMembers(t *testing.T) {
	tm := newTeam(t, Config{}, nil)
	visitor, _ := signedIn(t, tm.url, "")
	resp, err := visitor.Get(tm.url + "/admin")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusFound || loc != "/login?next=%2Fadmin" {
		t.Fatalf("signed out: %d to %q", resp.StatusCode, loc)
	}
	resp, err = visitor.Get(tm.url + loc) // a local hub signs in by email, on its front page
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); resp.StatusCode != http.StatusFound || loc != "/?next=%2Fadmin" {
		t.Fatalf("not the sign-in page: %d to %q", resp.StatusCode, loc)
	}
	if status, me := tm.get(t, visitor, "/api/me"); status != http.StatusUnauthorized || !strings.Contains(me, `"dev":true`) {
		t.Fatalf("signed-out me: %d %s", status, me)
	}
	// a form sent after the sign-in expired: its address takes no GET, so signing in leads to the front page
	if status, loc, _ := tm.post(t, visitor, "/api/devices/revoke", url.Values{"id": {"d-bob"}}); status != http.StatusFound || loc != "/login?next=%2F" {
		t.Fatalf("signed-out form: %d to %q", status, loc)
	}
	if status, me := tm.get(t, tm.bob, "/api/me"); status != http.StatusOK || !strings.Contains(me, `"handle":"bob"`) {
		t.Fatalf("bob's me: %d %s", status, me)
	}
}

// instance is one of two instances of a hub, with bob signed in to a browser on it.
type instance struct {
	h   *Hub
	url string
	bob *http.Client
}

// twoInstances starts two instances of one hub on one store and one bus, where alice, bob and carol are on the team.
func twoInstances(t *testing.T) (*instance, *instance) {
	t.Helper()
	st := store.NewMemory()
	ctx := context.Background()
	for _, h := range []string{"alice", "bob", "carol"} {
		_ = st.PutUser(ctx, store.User{Email: h + "@x.com", Handle: h})
		_ = st.PutDevice(ctx, store.Device{ID: "d-" + h, Email: h + "@x.com", TokenHash: hashToken("tok-" + h), Created: time.Now()})
	}
	b := &fanout{}
	start := func(name string) *instance {
		h, err := New(ctx, Config{Secret: []byte("0123456789abcdef"), Seed: seed(nil), Instance: name, DevLogin: true,
			PublicURL: "http://localhost", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}, st, b.open())
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(h.Handler())
		t.Cleanup(func() { srv.Close(); h.Close() })
		bob, _ := signedIn(t, srv.URL, "bob@x.com")
		return &instance{h: h, url: srv.URL, bob: bob}
	}
	return start("one"), start("two")
}
