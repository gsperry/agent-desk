package hub

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gsperry/agent-desk/internal/am"
)

func TestSourcesAreNamespaced(t *testing.T) {
	local := &fakeClient{}
	local.set(snapshot("idle"), nil)
	ctr := &fakeClient{}
	snap := snapshot("waiting")
	snap.Groups = []am.Group{{Path: "lab"}}
	snap.Sessions[0].Group = "lab"
	ctr.set(snap, nil)
	p := newPoller(local)
	p.SetSources([]Source{{Name: "ctr", Client: ctr}})
	p.Poll(context.Background())
	if !p.PollSource(context.Background(), Source{Name: "ctr", Client: ctr}) {
		t.Fatal("source did not answer")
	}
	st := p.State()
	if len(st.Sessions) != 2 {
		t.Fatalf("sessions %+v", st.Sessions)
	}
	l, c := st.Sessions[0], st.Sessions[1]
	if l.ID != "a" || l.Source != "" || c.ID != "ctr.a" || c.Source != "ctr" || c.Status != "waiting" {
		t.Fatalf("ids %q/%q %q/%q", l.ID, l.Source, c.ID, c.Source)
	}
	if c.Project.Key != "source:ctr:group:lab" || c.Project.Name != "ctr · lab" {
		t.Fatalf("project %+v", c.Project)
	}
	if len(st.Groups) != 0 || len(st.Sources) != 1 || st.Sources[0].State != SourceAvailable || len(st.Sources[0].Groups) != 1 {
		t.Fatalf("groups %+v sources %+v", st.Groups, st.Sources)
	}
}

func TestUnavailableSourceKeepsItsListAndBacksOff(t *testing.T) {
	ctr := &fakeClient{}
	ctr.set(snapshot("working"), nil)
	p := newPoller(&fakeClient{snap: snapshot()})
	src := Source{Name: "ctr", Client: ctr}
	p.SetSources([]Source{src})
	if st := p.State(); st.Sources[0].State != SourceConnecting {
		t.Fatalf("before the first snapshot: %+v", st.Sources)
	}
	p.PollSource(context.Background(), src)
	ctr.set(am.Snapshot{}, errors.New("docker exited with status 1: container ctr is not running"))
	for range 3 {
		p.PollSource(context.Background(), src)
	}
	st := p.State()
	s := st.Sources[0]
	if s.State != SourceUnavailable || s.Error == "" || s.RetryAt == "" || len(st.Sessions) != 1 || st.Sessions[0].ID != "ctr.a" {
		t.Fatalf("state %+v", st)
	}
	if p.parts["ctr"].fails != 3 {
		t.Fatalf("fails %d", p.parts["ctr"].fails)
	}
	ctr.set(snapshot("idle"), nil)
	p.PollSource(context.Background(), src)
	if st := p.State(); st.Sources[0].State != SourceAvailable || st.Sources[0].Error != "" || st.Sessions[0].Status != "idle" || p.parts["ctr"].fails != 0 {
		t.Fatalf("after recovery %+v", st)
	}
}

func TestBackoff(t *testing.T) {
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second}
	for i, w := range want {
		if got := backoff(i + 1); got != w {
			t.Fatalf("backoff(%d) = %s, want %s", i+1, got, w)
		}
	}
}

// hang is a source that never answers until its deadline.
type hang struct{}

func (hang) Snapshot(ctx context.Context) (am.Snapshot, error) {
	<-ctx.Done()
	return am.Snapshot{}, ctx.Err()
}

func TestHungSourceDoesNotStallLocal(t *testing.T) {
	local := &fakeClient{}
	local.set(snapshot("working"), nil)
	p := newPoller(local)
	p.Interval = 20 * time.Millisecond
	p.SourceTimeout = 50 * time.Millisecond
	p.SetSources([]Source{{Name: "stuck", Client: hang{}}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.Run(ctx)
	deadline := time.Now().Add(2 * time.Second)
	for local.calls.Load() < 5 {
		if time.Now().After(deadline) {
			t.Fatalf("local polled %d times while a source hung", local.calls.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
	local.set(snapshot("waiting"), nil)
	for {
		st := p.State()
		if len(st.Sessions) == 1 && st.Sessions[0].Status == "waiting" && len(st.Sources) == 1 && st.Sources[0].State == SourceUnavailable {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("state %+v", st)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
