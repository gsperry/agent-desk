package hub

import (
	"context"
	"sync"
	"time"
)

// ScreenQuestions reads a session's screen for a question or permission
// prompt. agent-manager's status can miss one: its hooks write working on
// every tool event, and a background subagent's tool calls run the same
// hooks after the main thread has stopped at a question; its screen rules
// can read finished from an earlier turn's "done" line still on screen.
// The screen is the source of truth for whether the session needs the
// user.
type ScreenQuestions struct {
	// Read returns the session's screen text.
	Read func(ctx context.Context, id string) (string, error)
	// Asks reports whether a screen shows a question with options.
	Asks func(screen string) bool
	// Every is the least time between reads of one session's screen. Zero
	// is 2 s. Hook writes trigger polls often while subagents work; this
	// keeps that to one tmux call per session per interval.
	Every time.Duration
	// Timeout bounds one read. Zero is 2 s.
	Timeout time.Duration
	// Now is the clock; nil is time.Now. Tests replace it.
	Now func() time.Time

	mu   sync.Mutex
	last map[string]screenCheck
}

type screenCheck struct {
	at     time.Time
	asking bool
}

// Up reports whether the session's screen shows a question, reading it
// again only when the last read is older than Every. A failed read is not
// a question.
func (q *ScreenQuestions) Up(ctx context.Context, id string) bool {
	now := time.Now
	if q.Now != nil {
		now = q.Now
	}
	every := q.Every
	if every == 0 {
		every = 2 * time.Second
	}
	q.mu.Lock()
	c, ok := q.last[id]
	q.mu.Unlock()
	if ok && now().Sub(c.at) < every {
		return c.asking
	}
	timeout := q.Timeout
	if timeout == 0 {
		timeout = 2 * time.Second
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	text, err := q.Read(rctx, id)
	asking := err == nil && q.Asks(text)
	q.mu.Lock()
	if q.last == nil {
		q.last = map[string]screenCheck{}
	}
	q.last[id] = screenCheck{at: now(), asking: asking}
	q.mu.Unlock()
	return asking
}
