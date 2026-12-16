package fleet

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gsperry/agent-desk/internal/am"
	"github.com/gsperry/agent-desk/internal/grouping"
	"github.com/gsperry/agent-desk/internal/hub"
	"github.com/gsperry/agent-desk/internal/locate"
	"github.com/gsperry/agent-desk/internal/pane"
	"github.com/gsperry/agent-desk/internal/run"
	"github.com/gsperry/agent-desk/internal/send"
)

// call is one recorded call to the fake agent-manager or tmux.
type call struct {
	container string
	argv      []string
}

// fakeSource sets up the fake docker and agent-manager from
// testdata/fakesource in a temporary directory, with a snapshot per
// container.
type fakeSource struct {
	t      *testing.T
	dir    string
	docker string
}

func newFakeSource(t *testing.T, containers ...string) *fakeSource {
	t.Helper()
	dir := t.TempDir()
	src, err := filepath.Abs("../../testdata/fakesource")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"agent-manager", "tmux"} {
		if err := os.Symlink(filepath.Join(src, "fake-agent-manager"), filepath.Join(dir, "bin", name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range containers {
		snap := `{"version":1,"manager_awake":true,"sessions":[{"id":"a1b2","name":"worker","tool":"claude","directory":"/work/x","status":"waiting","running":true,"agent_session_id":"11111111-2222-4333-8444-555555555555"}],"groups":[]}`
		if err := os.WriteFile(filepath.Join(dir, c+".snapshot.json"), []byte(snap), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FAKE_SOURCE_DIR", dir)
	return &fakeSource{t: t, dir: dir, docker: filepath.Join(src, "fake-docker")}
}

func (f *fakeSource) prefix(container string) []string {
	return []string{f.docker, "exec", "-i", container}
}

// conn is the source the way Agent Desk builds it: agent-manager and tmux
// through the prefix, run by the real process runner.
func (f *fakeSource) conn(container string) (Conn, *am.CLI) {
	cli := &am.CLI{Runner: run.Prefixed{Runner: run.Exec{}, Prefix: f.prefix(container)}, Bin: "agent-manager"}
	return Conn{Name: container, Backend: cli, Keys: pane.TmuxKeys{Runner: run.Prefixed{Runner: run.Exec{}, Prefix: f.prefix(container)}}}, cli
}

func (f *fakeSource) calls() []call {
	data, err := os.ReadFile(filepath.Join(f.dir, "calls.log"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		f.t.Fatal(err)
	}
	var out []call
	for _, rec := range strings.Split(strings.TrimSuffix(string(data), "\x1e"), "\x1e") {
		if rec == "" {
			continue
		}
		parts := strings.Split(rec, "\x1f")
		out = append(out, call{container: parts[0], argv: parts[1:]})
	}
	return out
}

func (f *fakeSource) reset() {
	_ = os.Remove(filepath.Join(f.dir, "calls.log"))
}

func (f *fakeSource) stop(container string, stopped bool) {
	path := filepath.Join(f.dir, container+".stopped")
	if stopped {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			f.t.Fatal(err)
		}
		return
	}
	_ = os.Remove(path)
}

// noLocal is a local backend that must not be called.
type noLocal struct{ Backend }

type noGit struct{}

func (noGit) Run(context.Context, string, ...string) ([]byte, error) {
	return nil, errors.New("not a repo")
}

type emptyLocal struct{}

func (emptyLocal) Snapshot(context.Context) (am.Snapshot, error) {
	return am.Snapshot{Version: 1, ManagerAwake: true}, nil
}

// fleetOf is a poller and router over the containers, as main wires them.
func fleetOf(t *testing.T, f *fakeSource, containers ...string) (*hub.Poller, *Router) {
	t.Helper()
	p := &hub.Poller{Client: emptyLocal{}, Resolver: &grouping.Resolver{Runner: noGit{}}}
	r := &Router{Local: Conn{Name: "local", Backend: noLocal{}}, Status: func(name string) (hub.SourceStatus, bool) {
		for _, s := range p.State().Sources {
			if s.Name == name {
				return s, true
			}
		}
		return hub.SourceStatus{}, false
	}}
	var conns []Conn
	var polled []hub.Source
	for _, c := range containers {
		conn, cli := f.conn(c)
		conns = append(conns, conn)
		polled = append(polled, hub.Source{Name: c, Client: cli})
	}
	r.SetConns(conns)
	p.SetSources(polled)
	return p, r
}

func pollAll(t *testing.T, p *hub.Poller, f *fakeSource, containers ...string) {
	t.Helper()
	for _, c := range containers {
		_, cli := f.conn(c)
		p.PollSource(context.Background(), hub.Source{Name: c, Client: cli})
	}
}

func TestPrefixAndArguments(t *testing.T) {
	f := newFakeSource(t, "ctr1")
	p, r := fleetOf(t, f, "ctr1")
	pollAll(t, p, f, "ctr1")
	f.reset()
	ctx := context.Background()
	pwned := filepath.Join(f.dir, "pwned")
	prompt := `it's "quoted"; touch ` + pwned + ` && echo $(touch ` + pwned + `) | cat`
	if err := r.Type(ctx, "ctr1.a1b2", prompt); err != nil {
		t.Fatal(err)
	}
	screen, err := r.Read(ctx, "ctr1.a1b2")
	if err != nil || screen != "fake screen of ctr1" {
		t.Fatalf("read %q, %v", screen, err)
	}
	if err := r.Send(ctx, "ctr1.a1b2", "Down", "Enter"); err != nil {
		t.Fatal(err)
	}
	// An id agent-manager would never issue still arrives as one argument.
	odd := `a b;"c'`
	_ = r.Type(ctx, "ctr1."+odd, "hi")
	want := []call{
		{"ctr1", []string{"agent-manager", "type", "--json", "--", "a1b2", prompt}},
		{"ctr1", []string{"agent-manager", "read", "--json", "--", "a1b2"}},
		{"ctr1", []string{"tmux", "-L", "agentmgr", "send-keys", "-t", "=am_a1b2:.0", "Down", "Enter"}},
		{"ctr1", []string{"agent-manager", "type", "--json", "--", odd, "hi"}},
	}
	got := f.calls()
	if len(got) != len(want) {
		t.Fatalf("calls %q, want %q", got, want)
	}
	for i := range want {
		if got[i].container != want[i].container || !slices.Equal(got[i].argv, want[i].argv) {
			t.Fatalf("call %d: %q %q, want %q %q", i, got[i].container, got[i].argv, want[i].container, want[i].argv)
		}
	}
	if _, err := os.Stat(pwned); err == nil {
		t.Fatal("text from a prompt ran as a command")
	}
	// tmux refuses an id that is not agent-manager's form before running.
	f.reset()
	if err := r.Send(ctx, "ctr1."+odd, "Enter"); err == nil {
		t.Fatal("keys sent to an odd id")
	}
	if c := f.calls(); len(c) != 0 {
		t.Fatalf("ran %q", c)
	}
}

func TestNamespacing(t *testing.T) {
	f := newFakeSource(t, "ctr1", "ctr2")
	p, r := fleetOf(t, f, "ctr1", "ctr2")
	pollAll(t, p, f, "ctr1", "ctr2")
	var ids []string
	for _, s := range p.State().Sessions {
		ids = append(ids, s.ID+"@"+s.Source)
	}
	if !slices.Equal(ids, []string{"ctr1.a1b2@ctr1", "ctr2.a1b2@ctr2"}) {
		t.Fatalf("sessions %q", ids)
	}
	f.reset()
	if err := r.Type(context.Background(), "ctr2.a1b2", "to two"); err != nil {
		t.Fatal(err)
	}
	if c := f.calls(); len(c) != 1 || c[0].container != "ctr2" || c[0].argv[4] != "a1b2" {
		t.Fatalf("calls %q", c)
	}
	// A bare id is local, and a source that is not configured is refused.
	var refused *send.Refused
	if err := r.Type(context.Background(), "nope.a1b2", "x"); !errors.As(err, &refused) {
		t.Fatalf("unknown source: %v", err)
	}
}

func TestUnavailableSource(t *testing.T) {
	f := newFakeSource(t, "ctr1", "ctr2")
	p, r := fleetOf(t, f, "ctr1", "ctr2")
	pollAll(t, p, f, "ctr1", "ctr2")
	f.stop("ctr2", true)
	pollAll(t, p, f, "ctr1", "ctr2")
	st := p.State()
	if len(st.Sources) != 2 || st.Sources[0].State != hub.SourceAvailable || st.Sources[1].State != hub.SourceUnavailable {
		t.Fatalf("sources %+v", st.Sources)
	}
	if !strings.Contains(st.Sources[1].Error, "container ctr2 is not running") || st.Sources[1].RetryAt == "" {
		t.Fatalf("error %q", st.Sources[1].Error)
	}
	f.reset()
	var refused *send.Refused
	err := r.Type(context.Background(), "ctr2.a1b2", "hi")
	if !errors.As(err, &refused) || refused.Reason != ReasonUnavailable || !strings.Contains(refused.Message, "not running") {
		t.Fatalf("type to a stopped source: %v", err)
	}
	if err := r.Type(context.Background(), "ctr1.a1b2", "hi"); err != nil {
		t.Fatalf("the other source: %v", err)
	}
	if c := f.calls(); len(c) != 1 || c[0].container != "ctr1" {
		t.Fatalf("calls %q", c)
	}
	f.stop("ctr2", false)
	pollAll(t, p, f, "ctr2")
	if st := p.State(); st.Sources[1].State != hub.SourceAvailable {
		t.Fatalf("after restart %+v", st.Sources[1])
	}
	if err := r.Type(context.Background(), "ctr2.a1b2", "back"); err != nil {
		t.Fatalf("after restart: %v", err)
	}
}

func TestTranscriptLookup(t *testing.T) {
	f := newFakeSource(t, "ctr1")
	p, _ := fleetOf(t, f, "ctr1")
	pollAll(t, p, f, "ctr1")
	projects := filepath.Join(t.TempDir(), "claude-home", "ctr1", "projects")
	path := filepath.Join(projects, "-work-x", "11111111-2222-4333-8444-555555555555.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := &locate.Locator{DefaultRoot: t.TempDir()}
	l.SetSources(map[string]string{"ctr1": projects})
	s := p.State().Sessions[0]
	got, err := l.FindIn(context.Background(), s.Source, s.AgentSessionID, s.Environment)
	if err != nil || got != path {
		t.Fatalf("found %q, %v", got, err)
	}
}

func TestSpawnReturnsNamespacedID(t *testing.T) {
	r := &Router{Local: Conn{Name: "local", Backend: spawner{id: "l1"}}}
	r.SetConns([]Conn{{Name: "ctr1", Backend: spawner{id: "c1"}}})
	if s, err := r.Spawn(context.Background(), am.SpawnRequest{}); err != nil || s.ID != "l1" {
		t.Fatalf("local %q %v", s.ID, err)
	}
	if s, err := r.Spawn(context.Background(), am.SpawnRequest{Source: "ctr1"}); err != nil || s.ID != "ctr1.c1" {
		t.Fatalf("source %q %v", s.ID, err)
	}
}

type spawner struct {
	Backend
	id string
}

func (s spawner) Spawn(context.Context, am.SpawnRequest) (am.Session, error) {
	return am.Session{ID: s.id}, nil
}

func TestTypedKeysGoThroughThePrefix(t *testing.T) {
	f := newFakeSource(t, "ctr1")
	p, r := fleetOf(t, f, "ctr1")
	pollAll(t, p, f, "ctr1")
	f.reset()
	ctx := context.Background()
	if err := r.Raw(ctx, "ctr1.a1b2", []byte("\x1b[Z")); err != nil {
		t.Fatal(err)
	}
	if err := r.Paste(ctx, "ctr1.a1b2", "one; $(two)\nthree"); err != nil {
		t.Fatal(err)
	}
	got := f.calls()
	if len(got) != 3 {
		t.Fatalf("calls %q", got)
	}
	if !slices.Equal(got[0].argv, []string{"tmux", "-L", "agentmgr", "send-keys", "-t", "=am_a1b2:.0", "-H", "1b", "5b", "5a"}) || got[0].container != "ctr1" {
		t.Fatalf("raw %q %q", got[0].container, got[0].argv)
	}
	if got[1].argv[3] != "set-buffer" || got[1].argv[len(got[1].argv)-1] != "one; $(two)\nthree" || got[2].argv[3] != "paste-buffer" {
		t.Fatalf("paste %q %q", got[1].argv, got[2].argv)
	}
}
