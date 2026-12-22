package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/gsperry/agent-desk/internal/am"
	"github.com/gsperry/agent-desk/internal/grouping"
	"github.com/gsperry/agent-desk/internal/sources"
)

// Snapshotter reads an agent-manager's snapshot.
type Snapshotter interface {
	Snapshot(ctx context.Context) (am.Snapshot, error)
}

// Source is an agent-manager other than the local one, such as one in a
// container. Each is polled on its own, so a slow or stopped one never
// holds up the others.
type Source struct {
	Name   string
	Client Snapshotter
}

// Poller reads agent-manager's snapshot on an interval, and early when a
// hook status file changes, and publishes the State when it differs. Other
// sources are polled alongside, each in its own loop with its own
// deadline and backoff.
type Poller struct {
	// Client is the local agent-manager.
	Client   Snapshotter
	Resolver *grouping.Resolver
	Interval time.Duration
	// HooksDir is watched for *.status writes. Empty disables the watcher.
	HooksDir string
	// SourceTimeout bounds each snapshot of another source. Zero is 3 s.
	SourceTimeout time.Duration
	// Activity reports when a session's transcript last changed. Nil leaves
	// LastActivity empty. Source is "" for local sessions.
	Activity func(ctx context.Context, source string, s am.Session) (time.Time, bool)
	// Interrupted reports a working Claude session whose turn the user
	// interrupted, so its status reads interrupted. Nil leaves statuses as
	// agent-manager reports them.
	Interrupted func(ctx context.Context, source string, s am.Session) bool
	// Asking reports a running session that has stopped at a question or
	// permission prompt while agent-manager reports another status, such
	// as working or finished, so its status reads waiting. id is the
	// session's id in the state, namespaced for other sources. Nil leaves
	// statuses as agent-manager reports them.
	Asking func(ctx context.Context, source string, s am.Session, id string) bool

	mu      sync.Mutex
	state   State
	encoded []byte
	subs    map[chan State]struct{}
	trigger chan struct{}
	once    sync.Once

	// local is the local agent-manager's part of the state; parts and
	// order are the other sources'.
	local   State
	parts   map[string]*part
	order   []Source
	runCtx  context.Context
	stopAll context.CancelFunc
}

// part is one source's share of the state.
type part struct {
	sessions []SessionView
	status   SourceStatus
	fails    int
	poke     chan struct{}
}

func (p *Poller) init() {
	p.once.Do(func() {
		p.trigger = make(chan struct{}, 1)
		p.subs = map[chan State]struct{}{}
		p.state = State{Sessions: []SessionView{}, Groups: []GroupView{}}
		p.local = p.state
		p.parts = map[string]*part{}
	})
}

// Trigger asks for a poll now. Calls while one is pending coalesce. Other
// sources poll early too, unless they are backing off after a failure.
func (p *Poller) Trigger() {
	p.init()
	select {
	case p.trigger <- struct{}{}:
	default:
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, pt := range p.parts {
		if pt.fails == 0 {
			select {
			case pt.poke <- struct{}{}:
			default:
			}
		}
	}
}

// SetSources replaces the other sources. Loops for the new list start at
// once when the poller runs, or when Run starts.
func (p *Poller) SetSources(list []Source) {
	p.init()
	p.mu.Lock()
	if p.stopAll != nil {
		p.stopAll()
		p.stopAll = nil
	}
	keep := map[string]*part{}
	for _, src := range list {
		pt := p.parts[src.Name]
		if pt == nil {
			pt = &part{status: SourceStatus{Name: src.Name, State: SourceConnecting}}
		}
		pt.poke = make(chan struct{}, 1)
		keep[src.Name] = pt
	}
	p.parts, p.order = keep, list
	if p.runCtx != nil {
		p.startLocked()
	}
	p.mu.Unlock()
	p.rebuild()
}

func (p *Poller) startLocked() {
	ctx, cancel := context.WithCancel(p.runCtx)
	p.stopAll = cancel
	for _, src := range p.order {
		go p.runSource(ctx, src, p.parts[src.Name].poke)
	}
}

func (p *Poller) State() State {
	p.init()
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// Subscribe returns a channel that always holds the newest State. A slow
// reader skips intermediate states rather than blocking the poller.
func (p *Poller) Subscribe() (<-chan State, func()) {
	p.init()
	ch := make(chan State, 1)
	p.mu.Lock()
	p.subs[ch] = struct{}{}
	p.mu.Unlock()
	return ch, func() {
		p.mu.Lock()
		delete(p.subs, ch)
		p.mu.Unlock()
	}
}

func (p *Poller) Run(ctx context.Context) {
	p.init()
	p.mu.Lock()
	p.runCtx = ctx
	p.startLocked()
	p.mu.Unlock()
	interval := p.Interval
	if interval == 0 {
		interval = time.Second
	}
	var watcher *fsnotify.Watcher
	defer func() {
		if watcher != nil {
			_ = watcher.Close()
		}
	}()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if watcher == nil && p.HooksDir != "" {
			watcher = p.watch(ctx)
		}
		p.Poll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-p.trigger:
		}
	}
}

// watch starts the hook watcher, or returns nil to retry on the next poll
// (the directory appears with the first agent-manager session).
func (p *Poller) watch(ctx context.Context) *fsnotify.Watcher {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil
	}
	if err := w.Add(p.HooksDir); err != nil {
		_ = w.Close()
		return nil
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-w.Events:
				if !ok {
					return
				}
				if strings.HasSuffix(ev.Name, ".status") && ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Remove) != 0 {
					p.Trigger()
				}
			case _, ok := <-w.Errors:
				if !ok {
					return
				}
			}
		}
	}()
	return w
}

// Poll reads the local snapshot and publishes the result if it changed.
func (p *Poller) Poll(ctx context.Context) {
	p.init()
	st := p.build(ctx)
	p.mu.Lock()
	p.local = st
	p.mu.Unlock()
	p.rebuild()
}

func (p *Poller) build(ctx context.Context) State {
	snap, err := p.Client.Snapshot(ctx)
	if err != nil {
		kind := ErrFailed
		if errors.Is(err, am.ErrNotInstalled) {
			kind = ErrNotInstalled
		}
		// Keep the last good list so a transient failure does not blank the
		// sidebar; the error banner says it may be stale.
		p.mu.Lock()
		prev := p.local
		p.mu.Unlock()
		prev.Error = &StateError{Kind: kind, Message: err.Error()}
		return prev
	}
	st := State{ManagerAwake: snap.ManagerAwake, Sessions: make([]SessionView, 0, len(snap.Sessions)), Groups: groupsOf(snap)}
	for _, s := range snap.Sessions {
		if s.Self {
			st.InsideSession = true
		}
		st.Sessions = append(st.Sessions, p.view(ctx, "", s, p.Resolver.Resolve(ctx, s)))
	}
	return st
}

func groupsOf(snap am.Snapshot) []GroupView {
	groups := []GroupView{}
	for _, g := range snap.Groups {
		if !g.Archived {
			groups = append(groups, GroupView{Path: g.Path, Directory: g.Directory})
		}
	}
	return groups
}

// view is a session as the state shows it, with its transcript activity
// and interrupted status.
func (p *Poller) view(ctx context.Context, source string, s am.Session, proj grouping.Project) SessionView {
	v := viewOf(s, proj)
	if source != "" {
		v.ID, v.Source = sources.Join(source, s.ID), source
	}
	if p.Activity != nil {
		if t, ok := p.Activity(ctx, source, s); ok {
			v.LastActivity = t.UTC().Format(time.RFC3339)
		}
	}
	if v.Status == "working" && p.Interrupted != nil && p.Interrupted(ctx, source, s) {
		v.Status = StatusInterrupted
	}
	if v.Running && v.Status != "waiting" && v.Status != "starting" && p.Asking != nil && p.Asking(ctx, source, s, v.ID) {
		v.Status = "waiting"
	}
	return v
}

// sourceProject groups another source's sessions by its group or folder,
// named with the source. Its folders are not on this Mac, so no git
// lookup runs.
func sourceProject(source string, s am.Session) grouping.Project {
	if s.Group != "" {
		return grouping.Project{Key: "source:" + source + ":group:" + s.Group, Name: source + " · " + s.Group, Kind: grouping.KindGroup}
	}
	dir := path.Clean(s.Directory)
	return grouping.Project{Key: "source:" + source + ":dir:" + dir, Name: source + " · " + path.Base(dir), Root: dir, Kind: grouping.KindDir}
}

// Backoff after failures: 1, 2, 4, 8, 16, then 30 seconds.
const maxBackoff = 30 * time.Second

func backoff(fails int) time.Duration {
	if fails > 5 {
		return maxBackoff
	}
	return min(maxBackoff, time.Second<<(fails-1))
}

func (p *Poller) runSource(ctx context.Context, src Source, poke chan struct{}) {
	interval := p.Interval
	if interval == 0 {
		interval = time.Second
	}
	for {
		delay := interval
		if !p.PollSource(ctx, src) {
			p.mu.Lock()
			if pt := p.parts[src.Name]; pt != nil {
				delay = backoff(pt.fails)
			}
			p.mu.Unlock()
		}
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-poke:
			t.Stop()
		}
	}
}

// PollSource reads one snapshot of another source and publishes the
// result, reporting whether the source answered.
func (p *Poller) PollSource(ctx context.Context, src Source) bool {
	p.init()
	timeout := p.SourceTimeout
	if timeout == 0 {
		timeout = 3 * time.Second
	}
	sctx, cancel := context.WithTimeout(ctx, timeout)
	snap, err := src.Client.Snapshot(sctx)
	cancel()
	if ctx.Err() != nil {
		return false
	}
	var sessions []SessionView
	if err == nil {
		sessions = make([]SessionView, 0, len(snap.Sessions))
		for _, s := range snap.Sessions {
			sessions = append(sessions, p.view(ctx, src.Name, s, sourceProject(src.Name, s)))
		}
	}
	p.mu.Lock()
	pt := p.parts[src.Name]
	if pt == nil {
		// Removed while the snapshot ran.
		p.mu.Unlock()
		return err == nil
	}
	if err != nil {
		pt.fails++
		// The last list stays, marked unavailable, so the sidebar does not
		// jump while a container restarts.
		pt.status = SourceStatus{Name: src.Name, State: SourceUnavailable, Error: err.Error(), RetryAt: time.Now().Add(backoff(pt.fails)).UTC().Format(time.RFC3339), Groups: pt.status.Groups}
	} else {
		pt.fails = 0
		pt.sessions = sessions
		pt.status = SourceStatus{Name: src.Name, State: SourceAvailable, ManagerAwake: snap.ManagerAwake, Groups: groupsOf(snap)}
	}
	p.mu.Unlock()
	p.rebuild()
	return err == nil
}

// rebuild merges the local state with every source's and publishes it.
func (p *Poller) rebuild() {
	p.mu.Lock()
	st := p.local
	if len(p.order) > 0 {
		st.Sessions = append([]SessionView{}, p.local.Sessions...)
		for _, src := range p.order {
			pt := p.parts[src.Name]
			st.Sessions = append(st.Sessions, pt.sessions...)
			st.Sources = append(st.Sources, pt.status)
		}
	}
	p.mu.Unlock()
	p.publish(st)
}

func (p *Poller) publish(st State) {
	encoded, err := json.Marshal(st)
	if err != nil {
		log.Printf("encode state: %v", err)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if bytes.Equal(encoded, p.encoded) {
		return
	}
	p.state, p.encoded = st, encoded
	for ch := range p.subs {
		select {
		case <-ch:
		default:
		}
		ch <- st
	}
}
