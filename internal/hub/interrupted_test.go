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

// Records around a question asked while a subagent works; the words are
// made up.
const (
	recAsk       = `{"type":"assistant","uuid":"a3","message":{"id":"m3","content":[{"type":"tool_use","id":"t3","name":"AskUserQuestion","input":{}}]}}`
	recTwoCalls  = `{"type":"assistant","uuid":"a4","message":{"id":"m4","content":[{"type":"tool_use","id":"t4","name":"Bash","input":{}},{"type":"tool_use","id":"t5","name":"Read","input":{}}]}}`
	recResult4   = `{"type":"user","uuid":"u4","message":{"content":[{"type":"tool_result","tool_use_id":"t4","content":"ok"}]}}`
	recResult5   = `{"type":"user","uuid":"u5","message":{"content":[{"type":"tool_result","tool_use_id":"t5","content":"ok"}]}}`
	recSideCall  = `{"type":"assistant","uuid":"a6","isSidechain":true,"message":{"id":"m6","content":[{"type":"tool_use","id":"t6","name":"Bash","input":{}}]}}`
	recHandback  = `{"type":"queue-operation","operation":"enqueue","content":"<agent-message from=\"x\">done</agent-message>"}`
	recCallStart = `{"type":"call-started","toolUseId":"t3","name":"AskUserQuestion","input":{}}`
)

func TestPendingTool(t *testing.T) {
	tests := []struct {
		name  string
		lines []string
		want  bool
	}{
		{"a question waiting for its answer", []string{recPrompt, recCallStart, recAsk}, true},
		{"bookkeeping after the question", []string{recAsk, recHandback, recQueue, recCost}, true},
		{"one of two parallel calls still running", []string{recTwoCalls, recResult4}, true},
		{"both parallel calls answered", []string{recTwoCalls, recResult5, recResult4}, false},
		{"a rejected call has its result", []string{recToolUse, recRejected, recInterrupt}, false},
		{"a turn that ended normally", []string{recPrompt, recReply, recStopHook}, false},
		{"a subagent's own call is not the main thread's", []string{recPrompt, recSideCall}, false},
		{"a result whose call is before the tail", []string{recResult4, recReply}, false},
		{"a cut line at the end", []string{recAsk, `{"type":"user","message":{"content":[{"type":"tool_res`}, true},
		{"empty", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pendingTool([]byte(strings.Join(tt.lines, "\n") + "\n")); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPendingFollowsTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "conv.jsonl")
	write := func(lines ...string) {
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		later := time.Now().Add(time.Duration(len(lines)) * time.Second)
		_ = os.Chtimes(path, later, later)
	}
	x := &Interrupts{}
	write(recPrompt, recAsk)
	if !x.Pending(path) || x.Ended(path) {
		t.Fatalf("pending=%v ended=%v, want a pending call and no interrupt", x.Pending(path), x.Ended(path))
	}
	write(recPrompt, recAsk, `{"type":"user","uuid":"u3","message":{"content":[{"type":"tool_result","tool_use_id":"t3","content":"answered"}]}}`)
	if x.Pending(path) {
		t.Fatal("the answer did not clear it")
	}
	if x.Pending(filepath.Join(t.TempDir(), "missing.jsonl")) {
		t.Fatal("a missing file read as pending")
	}
}
