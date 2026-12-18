package hub

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// StatusInterrupted is a Claude session whose turn the user interrupted:
// it waits at its prompt for what to do instead. Claude Code writes no
// end-of-turn records on an interrupt, so agent-manager keeps reporting
// working until the next prompt; Agent Desk tells the two apart from the
// transcript.
const StatusInterrupted = "interrupted"

// interruptTail is how much of a transcript's end is read.
const interruptTail = 64 << 10

// Interrupts reports whether a transcript ends in an interrupt, cached by
// size and modification time.
type Interrupts struct {
	mu    sync.Mutex
	cache map[string]interruptEntry
}

type interruptEntry struct {
	size        int64
	modTime     time.Time
	interrupted bool
	pending     bool
}

// Ended reports whether the transcript at path ends in an interrupt.
func (x *Interrupts) Ended(path string) bool {
	return x.read(path).interrupted
}

// Pending reports whether the transcript at path has a main-thread tool
// call with no result yet. A permission prompt or a question can be on
// screen only then.
func (x *Interrupts) Pending(path string) bool {
	return x.read(path).pending
}

func (x *Interrupts) read(path string) interruptEntry {
	info, err := os.Stat(path)
	if err != nil {
		return interruptEntry{}
	}
	x.mu.Lock()
	e, ok := x.cache[path]
	x.mu.Unlock()
	if ok && e.size == info.Size() && e.modTime.Equal(info.ModTime()) {
		return e
	}
	tail, err := readTail(path, interruptTail)
	if err != nil {
		return interruptEntry{}
	}
	e = interruptEntry{size: info.Size(), modTime: info.ModTime(), interrupted: endsInterrupted(tail), pending: pendingTool(tail)}
	x.mu.Lock()
	if x.cache == nil {
		x.cache = map[string]interruptEntry{}
	}
	x.cache[path] = e
	x.mu.Unlock()
	return e
}

func readTail(path string, n int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	start := max(info.Size()-n, 0)
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	if start > 0 {
		// The first line read is likely cut.
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	return data, nil
}

// turnRecord is the part of a transcript record that says whether a turn
// is still going.
type turnRecord struct {
	Type        string `json:"type"`
	IsSidechain bool   `json:"isSidechain"`
	Message     struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// endsInterrupted walks back from the transcript's end past bookkeeping
// (queue operations, request copies, titles, modes, costs, attachments)
// to the last record of the conversation itself. It is an interrupt when
// that is the user record Claude Code writes on Esc, "[Request interrupted
// by user…]". Anything else, a reply, a tool result, a new prompt, a
// notification or the end-of-turn summary, means the turn moved on.
func endsInterrupted(tail []byte) bool {
	lines := bytes.Split(bytes.TrimRight(tail, "\n"), []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		var r turnRecord
		if json.Unmarshal(lines[i], &r) != nil {
			// A line still being written, or not a record.
			continue
		}
		switch r.Type {
		case "user":
			return interruptText(r.Message.Content)
		case "assistant", "system":
			return false
		}
	}
	return false
}

// interruptText is the interrupt notice, as plain text or a text block.
func interruptText(content json.RawMessage) bool {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return strings.HasPrefix(strings.TrimSpace(s), "[Request interrupted")
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil || len(blocks) == 0 {
		return false
	}
	last := blocks[len(blocks)-1]
	return last.Type == "text" && strings.HasPrefix(strings.TrimSpace(last.Text), "[Request interrupted")
}

// pendingTool reports a main-thread tool call in the tail with no result
// after it. A result always follows its call, so a call inside the tail
// has its result inside the tail once it ran.
func pendingTool(tail []byte) bool {
	open := map[string]bool{}
	for line := range bytes.SplitSeq(tail, []byte("\n")) {
		var r turnRecord
		if json.Unmarshal(line, &r) != nil || r.IsSidechain || (r.Type != "assistant" && r.Type != "user") {
			continue
		}
		var blocks []struct {
			Type      string `json:"type"`
			ID        string `json:"id"`
			ToolUseID string `json:"tool_use_id"`
		}
		if json.Unmarshal(r.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch {
			case r.Type == "assistant" && b.Type == "tool_use" && b.ID != "":
				open[b.ID] = true
			case r.Type == "user" && b.Type == "tool_result":
				delete(open, b.ToolUseID)
			}
		}
	}
	return len(open) > 0
}
