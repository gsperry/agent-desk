package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Records in the shapes Claude Code 2.1.332 writes around an interrupt;
// the words are made up.
const (
	recPrompt    = `{"type":"user","uuid":"p1","message":{"role":"user","content":"Run the long check"}}`
	recToolUse   = `{"type":"assistant","uuid":"a1","message":{"id":"m1","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"make check"}}]}}`
	recRejected  = `{"type":"user","uuid":"r1","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"The user doesn't want to proceed with this tool use."}]}}`
	recInterrupt = `{"type":"user","uuid":"i1","message":{"content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}`
	recPlainInt  = `{"type":"user","uuid":"i2","message":{"content":"[Request interrupted by user]"}}`
	recQueue     = `{"type":"queue-operation","operation":"enqueue","timestamp":"2026-12-02T10:00:00Z"}`
	recCost      = `{"type":"cost-state","startTime":"2026-12-02T09:00:00Z","totalCostUSD":0.1}`
	recReply     = `{"type":"assistant","uuid":"a2","message":{"id":"m2","content":[{"type":"text","text":"Stopped."}]}}`
	recStopHook  = `{"type":"system","subtype":"stop_hook_summary","uuid":"s1"}`
	recNotice    = `{"type":"user","uuid":"n1","message":{"content":"<task-notification>\n<task-id>x</task-id>\n<status>completed</status>\n</task-notification>"}}`
)

func TestEndsInterrupted(t *testing.T) {
	tests := []struct {
		name  string
		lines []string
		want  bool
	}{
		{"interrupted during a tool call", []string{recPrompt, recToolUse, recRejected, recInterrupt}, true},
		{"interrupted while writing a reply", []string{recPrompt, recPlainInt}, true},
		{"bookkeeping after the interrupt", []string{recToolUse, recRejected, recInterrupt, recQueue, recCost}, true},
		{"a cut line at the end", []string{recInterrupt, `{"type":"assist`}, true},
		{"a new prompt after it", []string{recInterrupt, recPrompt}, false},
		{"a notification started a new turn", []string{recInterrupt, recQueue, recNotice}, false},
		{"the agent replied after it", []string{recInterrupt, recReply, recStopHook}, false},
		{"a turn that ended normally", []string{recPrompt, recReply, recStopHook}, false},
		{"still working on a tool", []string{recPrompt, recToolUse}, false},
		{"a rejected tool alone is not an interrupt", []string{recToolUse, recRejected}, false},
		{"empty", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := endsInterrupted([]byte(strings.Join(tt.lines, "\n") + "\n")); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestInterruptsFollowsTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "conv.jsonl")
	write := func(lines ...string) {
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		later := time.Now().Add(time.Duration(len(lines)) * time.Second)
		_ = os.Chtimes(path, later, later)
	}
	x := &Interrupts{}
	write(recPrompt, recToolUse, recRejected, recInterrupt)
	if !x.Ended(path) {
		t.Fatal("interrupt not seen")
	}
	write(recPrompt, recToolUse, recRejected, recInterrupt, recPrompt)
	if x.Ended(path) {
		t.Fatal("the next prompt did not clear it")
	}
	// A long transcript: only the end is read.
	long := make([]string, 0, 3000)
	for range 3000 {
		long = append(long, recReply)
	}
	write(append(long, recInterrupt)...)
	if !x.Ended(path) {
		t.Fatal("interrupt at the end of a long transcript not seen")
	}
	if x.Ended(filepath.Join(t.TempDir(), "missing.jsonl")) {
		t.Fatal("a missing file read as interrupted")
	}
}
