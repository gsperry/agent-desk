package hub

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gsperry/agent-desk/internal/am"
)

func TestScreenQuestions(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	screen, reads := "question", 0
	var readErr error
	q := &ScreenQuestions{
		Read: func(_ context.Context, _ string) (string, error) {
			reads++
			return screen, readErr
		},
		Asks:  func(s string) bool { return s == "question" },
		Every: 2 * time.Second,
		Now:   func() time.Time { return now },
	}
	ctx := context.Background()
	if !q.Up(ctx, "a") || reads != 1 {
		t.Fatalf("first read: reads=%d", reads)
	}
	// Within Every, the last answer stands without another tmux call.
	screen = "prompt"
	now = now.Add(time.Second)
	if !q.Up(ctx, "a") || reads != 1 {
		t.Fatalf("read again too soon: reads=%d", reads)
	}
	// Each session has its own interval.
	if q.Up(ctx, "b") || reads != 2 {
		t.Fatalf("other session: reads=%d", reads)
	}
	now = now.Add(2 * time.Second)
	if q.Up(ctx, "a") || reads != 3 {
		t.Fatalf("after the interval: reads=%d", reads)
	}
	// A failed read is not a question.
	screen, readErr = "question", errors.New("no pane")
	now = now.Add(3 * time.Second)
	if q.Up(ctx, "a") {
		t.Fatal("a failed read counted as a question")
	}
}

// A session agent-manager reports working reads waiting while it has
// stopped at a question; other statuses, an interrupt and a session that
// is not running are left alone.
func TestAskingStatus(t *testing.T) {
	snap := snapshot("working", "working", "finished", "working", "working")
	for i := range snap.Sessions {
		snap.Sessions[i].Running = snap.Sessions[i].ID != "e"
	}
	p := newPoller(&fakeClient{snap: snap})
	p.Interrupted = func(_ context.Context, _ string, s am.Session) bool { return s.ID == "d" }
	var asked []string
	p.Asking = func(_ context.Context, _ string, s am.Session, id string) bool {
		asked = append(asked, id)
		return true
	}
	p.Poll(context.Background())
	var got []string
	for _, s := range p.State().Sessions {
		got = append(got, s.Status)
	}
	if want := "waiting,waiting,finished,interrupted,working"; strings.Join(got, ",") != want {
		t.Fatalf("statuses = %v, want %s", got, want)
	}
	if strings.Join(asked, ",") != "a,b" {
		t.Fatalf("asked about %v, want a and b only", asked)
	}
}
