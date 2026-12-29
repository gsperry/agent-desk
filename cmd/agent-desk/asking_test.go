package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/gsperry/agent-desk/internal/am"
	"github.com/gsperry/agent-desk/internal/hub"
	"github.com/gsperry/agent-desk/internal/locate"
)

type screens map[string]string

func (s screens) Read(_ context.Context, id string) (string, error) {
	if t, ok := s[id]; ok {
		return t, nil
	}
	return "", errors.New("no pane")
}

func (s screens) ReadStyled(ctx context.Context, id string) (string, error) { return s.Read(ctx, id) }

// modelPicker is Claude Code's /model panel, as Agent Desk drives it.
const modelPicker = `▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔
  Select model
    1. Default       Use the default model
  ❯ 2. Sonnet 5.5 ✔  Custom Sonnet model
  ◐ Medium effort (default) ←/→ to adjust
  s to use this session only · Enter to save · Esc to cancel
`

func readScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "internal", "pane", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A working session reads as asking only when its transcript has a tool
// call waiting and its screen shows a question; made-up records.
func TestScreenAsking(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "projects", "-p")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	const (
		pendingID  = "11111111-1111-4111-8111-111111111111"
		answeredID = "22222222-2222-4222-8222-222222222222"
		newID      = "33333333-3333-4333-8333-333333333333"
		ask        = `{"type":"assistant","uuid":"a1","message":{"id":"m1","content":[{"type":"tool_use","id":"t1","name":"AskUserQuestion","input":{}}]}}` + "\n"
		answer     = `{"type":"user","uuid":"u1","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}` + "\n"
	)
	if err := os.WriteFile(filepath.Join(dir, pendingID+".jsonl"), []byte(ask), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, answeredID+".jsonl"), []byte(ask+answer), 0o600); err != nil {
		t.Fatal(err)
	}
	scr := screens{
		"ask":      readScreen(t, "ask-2351.txt"),
		"perm":     readScreen(t, "permission-2351-rule.txt"),
		"working":  readScreen(t, "idle.txt"),
		"panel":    readScreen(t, "panel-rewind-2347.txt"),
		"answered": readScreen(t, "ask-2351.txt"),
		"trust":    readScreen(t, "trust-2356.txt"),
		"picker":   modelPicker,
	}
	asking := screenAsking(&locate.Locator{DefaultRoot: root}, &hub.Interrupts{}, scr)
	tests := []struct {
		id, conv, tool, source string
		want                   bool
	}{
		{"ask", pendingID, "claude", "", true},
		{"perm", pendingID, "claude", "", true},
		{"working", pendingID, "claude", "", false},
		{"panel", pendingID, "claude", "", false},
		{"missing", pendingID, "claude", "", false},
		// No call waiting: the screen is not read, whatever it shows.
		{"answered", answeredID, "claude", "", false},
		{"ask", pendingID, "codex", "", false},
		// No transcript yet: a startup question counts, an empty prompt
		// or the model picker does not.
		{"trust", newID, "claude", "", true},
		{"working", newID, "claude", "", false},
		{"picker", newID, "claude", "", false},
		// Transcripts of this source cannot be read.
		{"trust", newID, "claude", "unread", false},
	}
	for _, tt := range tests {
		s := am.Session{ID: tt.id, Tool: tt.tool, AgentSessionID: tt.conv, Running: true}
		if got := asking(context.Background(), tt.source, s, tt.id); got != tt.want {
			t.Errorf("%s (%s, %s) = %v, want %v", tt.id, tt.tool, tt.conv[:4], got, tt.want)
		}
	}
}
