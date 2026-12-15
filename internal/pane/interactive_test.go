package pane

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gsperry/agent-desk/internal/hub"
	"github.com/gsperry/agent-desk/internal/send"
)

// runs records every command a TmuxKeys runs.
type runs struct{ got [][]string }

func (r *runs) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.got = append(r.got, append([]string{name}, args...))
	return nil, nil
}

func TestRawKeys(t *testing.T) {
	r := &runs{}
	k := TmuxKeys{Runner: r}
	// Shift+Tab, as xterm sends it, then a and Ctrl+C.
	if err := k.Raw(context.Background(), "a1b2", []byte("\x1b[Za\x03")); err != nil {
		t.Fatal(err)
	}
	want := []string{"tmux", "-L", "agentmgr", "send-keys", "-t", "=am_a1b2:.0", "-H", "1b", "5b", "5a", "61", "03"}
	if len(r.got) != 1 || !slices.Equal(r.got[0], want) {
		t.Fatalf("ran %q, want %q", r.got, want)
	}
	if err := k.Raw(context.Background(), "a b;c", []byte("x")); err == nil || len(r.got) != 1 {
		t.Fatalf("odd id: %v, ran %d", err, len(r.got))
	}
}

func TestPasteKeys(t *testing.T) {
	r := &runs{}
	text := "-first line\nsecond; $(not run)"
	if err := (TmuxKeys{Runner: r}).Paste(context.Background(), "a1b2", text); err != nil {
		t.Fatal(err)
	}
	if len(r.got) != 2 {
		t.Fatalf("ran %q", r.got)
	}
	set, paste := r.got[0], r.got[1]
	name := set[5]
	if !strings.HasPrefix(name, "agentdesk-") || !slices.Equal(set, []string{"tmux", "-L", "agentmgr", "set-buffer", "-b", name, "--", text}) {
		t.Fatalf("set-buffer %q", set)
	}
	if !slices.Equal(paste, []string{"tmux", "-L", "agentmgr", "paste-buffer", "-p", "-d", "-b", name, "-t", "=am_a1b2:.0"}) {
		t.Fatalf("paste-buffer %q", paste)
	}
}

func TestFileKeysRecordsTyping(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.log")
	k := FileKeys{Path: path}
	if err := k.Raw(context.Background(), "a1", []byte("\x1b[A")); err != nil {
		t.Fatal(err)
	}
	if err := k.Paste(context.Background(), "a1", "two\nlines"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "a1 raw 1b5b41\na1 paste \"two\\nlines\"\n" {
		t.Fatalf("log %q", b)
	}
}

// countingReader counts screen reads.
type countingReader struct {
	screen string
	reads  atomic.Int32
}

func (c *countingReader) Read(context.Context, string) (string, error) {
	c.reads.Add(1)
	return c.screen, nil
}

func (c *countingReader) ReadStyled(context.Context, string) (string, error) { return c.screen, nil }

// typed records what reaches the pane.
type typed struct {
	raw   []string
	paste []string
}

func (k *typed) Send(context.Context, string, ...string) error { return nil }

func (k *typed) Raw(_ context.Context, id string, data []byte) error {
	k.raw = append(k.raw, id+":"+string(data))
	return nil
}

func (k *typed) Paste(_ context.Context, id, text string) error {
	k.paste = append(k.paste, id+":"+text)
	return nil
}

func TestType(t *testing.T) {
	st := hub.State{Sessions: []hub.SessionView{{ID: "s1", Running: true}, {ID: "s2", Running: false}}}
	shell := "agent-manager: agent exited - revive it in Agent Manager to relaunch it here.\nuser@host:~$\n"
	tests := []struct {
		name   string
		id     string
		in     Interactive
		screen string
		reason send.Reason
		raw    string
		paste  string
	}{
		{"keys", "s1", Interactive{Data: "\x1b[Z"}, "❯ \n", "", "s1:\x1b[Z", ""},
		{"paste", "s1", Interactive{Data: "a\nb", Paste: true}, "❯ \n", "", "", "s1:a\nb"},
		{"empty", "s1", Interactive{}, "", send.ReasonTooLong, "", ""},
		{"too many keys", "s1", Interactive{Data: strings.Repeat("x", MaxKeys+1)}, "", send.ReasonTooLong, "", ""},
		{"a long paste", "s1", Interactive{Data: strings.Repeat("x", MaxKeys+1), Paste: true}, "❯ \n", "", "", "s1:" + strings.Repeat("x", MaxKeys+1)},
		{"not UTF-8", "s1", Interactive{Data: "\xff"}, "", send.ReasonTooLong, "", ""},
		{"not running", "s2", Interactive{Data: "x"}, "", send.ReasonNotRunning, "", ""},
		{"unknown", "nope", Interactive{Data: "x"}, "", send.ReasonUnknownSession, "", ""},
		{"exited shell", "s1", Interactive{Data: "ls\r"}, shell, ReasonExitedShell, "", ""},
		{"exited shell, confirmed", "s1", Interactive{Data: "ls\r", Shell: true}, shell, "", "s1:ls\r", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			k := &typed{}
			a := &Answerer{Sessions: &fakeSessions{st: st}, Reader: &countingReader{screen: tt.screen}, Keys: k}
			err := a.Type(context.Background(), tt.id, tt.in)
			if tt.reason != "" {
				var refused *send.Refused
				if !errors.As(err, &refused) || refused.Reason != tt.reason {
					t.Fatalf("err = %v, want %s", err, tt.reason)
				}
				if len(k.raw)+len(k.paste) != 0 {
					t.Fatalf("typed on refusal: %q %q", k.raw, k.paste)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tt.raw != "" && (len(k.raw) != 1 || k.raw[0] != tt.raw) {
				t.Fatalf("raw %q", k.raw)
			}
			if tt.paste != "" && (len(k.paste) != 1 || k.paste[0] != tt.paste) {
				t.Fatalf("paste %q", k.paste)
			}
		})
	}
}

func TestTypeChecksTheScreenNowAndThen(t *testing.T) {
	r := &countingReader{screen: "❯ \n"}
	a := &Answerer{Sessions: &fakeSessions{st: hub.State{Sessions: []hub.SessionView{{ID: "s1", Running: true}}}}, Reader: r, Keys: &typed{}}
	for range 5 {
		if err := a.Type(context.Background(), "s1", Interactive{Data: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	if n := r.reads.Load(); n != 1 {
		t.Fatalf("read the screen %d times for 5 quick keys", n)
	}
}

func TestTypeWaitsForOtherFlows(t *testing.T) {
	locks := &send.Locks{}
	locks.Claim("s1")
	k := &typed{}
	a := &Answerer{Sessions: &fakeSessions{st: hub.State{Sessions: []hub.SessionView{{ID: "s1", Running: true}}}}, Reader: &countingReader{screen: "❯ \n"}, Keys: k, Locks: locks}
	var refused *send.Refused
	if err := a.Type(context.Background(), "s1", Interactive{Data: "x"}); !errors.As(err, &refused) || refused.Reason != send.ReasonBusy || len(k.raw) != 0 {
		t.Fatalf("while a reply is typed: %v, typed %q", err, k.raw)
	}
}
