package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gsperry/agent-desk/internal/am"
	"github.com/gsperry/agent-desk/internal/fleet"
	"github.com/gsperry/agent-desk/internal/hub"
	"github.com/gsperry/agent-desk/internal/locate"
	"github.com/gsperry/agent-desk/internal/pane"
	"github.com/gsperry/agent-desk/internal/paste"
	procrun "github.com/gsperry/agent-desk/internal/run"
	"github.com/gsperry/agent-desk/internal/server"
	"github.com/gsperry/agent-desk/internal/sources"
)

// sourcesPath is sources.json in Agent Desk's config folder, or in the
// fixture directory in fixture mode.
func sourcesPath(fixtures string) (string, error) {
	if fixtures != "" {
		return filepath.Join(fixtures, "sources.json"), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "agent-desk", "sources.json"), nil
}

// sourceStatus reads a source's state from the poller, for the router.
func sourceStatus(p *hub.Poller) fleet.Status {
	return func(name string) (hub.SourceStatus, bool) {
		for _, s := range p.State().Sources {
			if s.Name == name {
				return s, true
			}
		}
		return hub.SourceStatus{}, false
	}
}

// sourceConn is a source's agent-manager and tmux, each reached through
// the source's prefix. In fixture mode a source is a fixture directory,
// <fixtures>/sources/<name>, stopped while it holds a file named stopped.
func sourceConn(fixtures string, s sources.Source) (fleet.Conn, hub.Snapshotter) {
	if fixtures != "" {
		dir := filepath.Join(fixtures, "sources", s.Name)
		f := stoppable{Fixture: am.Fixture{Path: filepath.Join(dir, "snapshot.json")}, flag: filepath.Join(dir, "stopped")}
		return fleet.Conn{Name: s.Name, Backend: f, Keys: pane.FileKeys{Path: filepath.Join(dir, "keys.log")}}, f
	}
	cli := &am.CLI{Runner: procrun.Prefixed{Runner: procrun.Exec{}, Prefix: s.Prefix}, Bin: "agent-manager"}
	keys := pane.TmuxKeys{Runner: procrun.Prefixed{Runner: procrun.Exec{Timeout: 5 * time.Second}, Prefix: s.Prefix}}
	return fleet.Conn{Name: s.Name, Backend: cli, Keys: keys}, cli
}

// stoppable is a fixture source that fails like a stopped container while
// its flag file exists.
type stoppable struct {
	am.Fixture
	flag string
}

func (s stoppable) Snapshot(ctx context.Context) (am.Snapshot, error) {
	if _, err := os.Stat(s.flag); err == nil {
		return am.Snapshot{}, errors.New("docker exited with status 1: Error response from daemon: container is not running")
	}
	return s.Fixture.Snapshot(ctx)
}

// expandFixtures lets a fixture sources.json name folders inside the
// fixture directory as ${FIXTURES}.
func expandFixtures(fixtures string) func(sources.Config) sources.Config {
	if fixtures == "" {
		return nil
	}
	abs, _ := filepath.Abs(fixtures)
	return func(c sources.Config) sources.Config {
		out := c
		out.PasteDir = strings.ReplaceAll(c.PasteDir, "${FIXTURES}", abs)
		out.Sources = make([]sources.Source, len(c.Sources))
		for i, s := range c.Sources {
			s.Projects = strings.ReplaceAll(s.Projects, "${FIXTURES}", abs)
			out.Sources[i] = s
		}
		return out
	}
}

// applySources points the poller, the router, the transcript locator and
// the paste folder at a loaded config.
func applySources(fixtures string, p *hub.Poller, r *fleet.Router, l *locate.Locator, pastes *pasteDir) func(sources.Config) {
	return func(c sources.Config) {
		conns := make([]fleet.Conn, 0, len(c.Sources))
		polled := make([]hub.Source, 0, len(c.Sources))
		projects := make(map[string]string, len(c.Sources))
		for _, s := range c.Sources {
			conn, snap := sourceConn(fixtures, s)
			conns = append(conns, conn)
			polled = append(polled, hub.Source{Name: s.Name, Client: snap})
			projects[s.Name] = s.Projects
		}
		r.SetConns(conns)
		l.SetSources(projects)
		p.SetSources(polled)
		pastes.set(c.PasteDir)
	}
}

// pasteDir is the paste store for the folder sources.json names, or the
// default one.
type pasteDir struct {
	def string
	mu  sync.Mutex
	dir string
}

func (d *pasteDir) set(dir string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.dir = dir
}

func (d *pasteDir) store() paste.Store {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dir != "" {
		return paste.Store{Dir: d.dir}
	}
	return paste.Store{Dir: d.def}
}

func (d *pasteDir) Save(data []byte) (string, error) { return d.store().Save(data) }

// Dir is the folder pasted images go to now.
func (d *pasteDir) Dir() string { return d.store().Dir }

func (d *pasteDir) Cleanup(age time.Duration, now time.Time) int {
	return d.store().Cleanup(age, now)
}

// sourcesInfo is what Settings shows: the loaded sources.json and the
// folder pasted images go to.
type sourcesInfo struct {
	c      *sources.Controller
	pastes *pasteDir
}

func (s sourcesInfo) Sources() server.SourcesView {
	return server.SourcesView{Info: s.c.Info(), PasteDir: s.pastes.Dir()}
}
