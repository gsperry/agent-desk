// Package manage starts, stops and files agent sessions through
// agent-manager, checking each request against the current state first.
package manage

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/gsperry/agent-desk/internal/am"
	"github.com/gsperry/agent-desk/internal/hub"
	"github.com/gsperry/agent-desk/internal/send"
)

type Backend interface {
	Spawn(ctx context.Context, r am.SpawnRequest) (am.Session, error)
	Kill(ctx context.Context, id string) error
	Revive(ctx context.Context, id string) error
	Archive(ctx context.Context, id string, restore bool) error
	Rename(ctx context.Context, id, name string) error
	Move(ctx context.Context, id, group string) error
	CreateGroup(ctx context.Context, path, directory string) error
	DeleteGroup(ctx context.Context, path string) error
	Settings(ctx context.Context) ([]am.Setting, error)
}

// SourceSettings reads another source's agent-manager settings, so the
// new session form offers that source's CLIs.
type SourceSettings interface {
	SettingsIn(ctx context.Context, source string) ([]am.Setting, error)
}

type Sessions interface {
	State() hub.State
	Trigger()
}

type Manager struct {
	Sessions Sessions
	Backend  Backend
	// Home is the folder ~/ stands for; empty is the user's home.
	Home string

	mu sync.Mutex
	// resuming holds conversations being reopened, which the session list
	// shows only once agent-manager has started them.
	resuming map[string]bool
}

// claimResume marks a conversation as being reopened, or reports false
// when another request already is.
func (m *Manager) claimResume(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.resuming[id] {
		return false
	}
	if m.resuming == nil {
		m.resuming = map[string]bool{}
	}
	m.resuming[id] = true
	return true
}

func (m *Manager) releaseResume(id string) {
	m.mu.Lock()
	delete(m.resuming, id)
	m.mu.Unlock()
}

// Options is what the new session form offers.
type Options struct {
	Tools           []string        `json:"tools"`
	DefaultTool     string          `json:"defaultTool"`
	WorktreeDefault bool            `json:"worktreeDefault"`
	Groups          []hub.GroupView `json:"groups"`
	// Home is the folder ~/ stands for, so the form can show paths under
	// it as ~/….
	Home string `json:"home,omitempty"`
}

const reasonInvalid send.Reason = "invalid"

func refuse(format string, args ...any) error {
	return &send.Refused{Reason: reasonInvalid, Message: fmt.Sprintf(format, args...)}
}

// Options is the new session form's choices for the local source.
func (m *Manager) Options(ctx context.Context) (Options, error) {
	return m.OptionsFor(ctx, "")
}

// OptionsFor is the new session form's choices for a source; "" is local.
// Another source's folders are not on this Mac, so it has no home.
func (m *Manager) OptionsFor(ctx context.Context, source string) (Options, error) {
	var settings []am.Setting
	var err error
	if source == "" {
		settings, err = m.Backend.Settings(ctx)
	} else if ss, ok := m.Backend.(SourceSettings); ok {
		settings, err = ss.SettingsIn(ctx, source)
	} else {
		return Options{}, refuse("Sessions cannot be started in %s.", source)
	}
	if err != nil {
		return Options{}, err
	}
	tools, def, wt := am.OfferedTools(settings)
	groups, ok := groupsIn(m.Sessions.State(), source)
	if !ok {
		return Options{}, refuse("There is no source named %s.", source)
	}
	o := Options{Tools: tools, DefaultTool: def, WorktreeDefault: wt, Groups: groups}
	if source == "" {
		o.Home, _ = m.home()
	}
	return o, nil
}

// groupsIn is a source's groups; "" is local.
func groupsIn(st hub.State, source string) ([]hub.GroupView, bool) {
	if source == "" {
		return st.Groups, true
	}
	for _, s := range st.Sources {
		if s.Name == source {
			return s.Groups, true
		}
	}
	return nil, false
}

const (
	maxName   = 80
	maxPrompt = 64 << 10
)

var (
	groupPath = regexp.MustCompile(`^[\pL\pN _.-]+(/[\pL\pN _.-]+)*$`)
	// modelValue covers model ids such as claude-opus-4-1, gpt-5.1 or
	// opus[1m]; anything else, such as a value starting with a dash that a
	// CLI could read as a flag, is refused before it reaches one.
	modelValue = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:\[\]-]{0,99}$`)
	// conversationID matches Claude Code's conversation ids (UUIDs).
	conversationID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,127}$`)
)

func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' })
}

// Spawn validates a new session and starts it.
func (m *Manager) Spawn(ctx context.Context, r am.SpawnRequest) (am.Session, error) {
	r.Source = strings.TrimSpace(r.Source)
	opts, err := m.OptionsFor(ctx, r.Source)
	if err != nil {
		return am.Session{}, err
	}
	r.Name = strings.TrimSpace(r.Name)
	r.Model = strings.TrimSpace(r.Model)
	r.Effort = strings.TrimSpace(r.Effort)
	r.Prompt = strings.TrimSpace(strings.ReplaceAll(r.Prompt, "\r\n", "\n"))
	switch {
	case r.Tool == "":
		r.Tool = opts.DefaultTool
	case !slices.Contains(opts.Tools, r.Tool):
		return am.Session{}, refuse("%s is not one of the CLIs agent-manager offers (%s).", r.Tool, strings.Join(opts.Tools, ", "))
	}
	if len(r.Name) > maxName || strings.ContainsFunc(r.Name, unicode.IsControl) {
		return am.Session{}, refuse("The name must be at most %d characters with no control characters.", maxName)
	}
	for _, v := range []string{r.Model, r.Effort} {
		if v != "" && !modelValue.MatchString(v) {
			return am.Session{}, refuse("Model and effort start with a letter or digit and take letters, digits and . _ : - [ ] only.")
		}
	}
	if len(r.Prompt) > maxPrompt || hasControl(r.Prompt) {
		return am.Session{}, refuse("The first prompt is too long or holds control characters.")
	}
	if err := m.checkResume(&r); err != nil {
		return am.Session{}, err
	}
	var dir string
	if r.Source == "" {
		dir, err = m.existingDir(r.Directory)
	} else {
		dir, err = sourceDir(r.Directory)
	}
	if err != nil {
		return am.Session{}, err
	}
	r.Directory = dir
	if r.Group != "" && !hasGroup(opts.Groups, r.Group) {
		return am.Session{}, refuse("Group %q does not exist.", r.Group)
	}
	if r.Resume != "" {
		if !m.claimResume(r.Resume) {
			return am.Session{}, refuse("This conversation is already being reopened.")
		}
		defer m.releaseResume(r.Resume)
	}
	s, err := m.Backend.Spawn(ctx, r)
	m.Sessions.Trigger()
	return s, err
}

// checkResume validates a request to reopen a saved conversation. Claude
// Code finds a conversation by the directory it was saved in, so a new
// worktree cannot resume it, and a conversation one session already runs
// must not get a second process writing the same transcript.
func (m *Manager) checkResume(r *am.SpawnRequest) error {
	r.Resume = strings.TrimSpace(r.Resume)
	if r.Resume == "" {
		return nil
	}
	if !conversationID.MatchString(r.Resume) {
		return refuse("That is not a conversation id.")
	}
	if r.Source != "" {
		return refuse("Saved conversations can be resumed only on this Mac.")
	}
	if r.Tool != "claude" {
		return refuse("Only Claude Code conversations can be resumed here.")
	}
	if r.Worktree {
		return refuse("A resumed conversation runs in the directory it was saved in, not a new worktree.")
	}
	for _, s := range m.Sessions.State().Sessions {
		if s.AgentSessionID != r.Resume {
			continue
		}
		if s.Running {
			return refuse("Session %s already runs this conversation. Open it instead.", s.Name)
		}
		return refuse("Session %s holds this conversation. Revive it instead.", s.Name)
	}
	return nil
}

func (m *Manager) existingDir(p string) (string, error) {
	p = strings.TrimSpace(p)
	if strings.ContainsFunc(p, unicode.IsControl) {
		return "", refuse("The directory path holds control characters.")
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := m.home(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/"))
		}
	}
	if !filepath.IsAbs(p) {
		return "", refuse("Choose a directory with a full path.")
	}
	p = filepath.Clean(p)
	info, err := os.Stat(p)
	if err != nil || !info.IsDir() {
		return "", refuse("%s is not a directory.", p)
	}
	return p, nil
}

// sourceDir checks a directory inside another source. It is not on this
// Mac, so only its form is checked; agent-manager there refuses one that
// does not exist.
func sourceDir(p string) (string, error) {
	p = strings.TrimSpace(p)
	switch {
	case strings.ContainsFunc(p, unicode.IsControl):
		return "", refuse("The directory path holds control characters.")
	case !strings.HasPrefix(p, "/"):
		return "", refuse("Choose a directory with a full path inside the source.")
	}
	return path.Clean(p), nil
}

func hasGroup(groups []hub.GroupView, path string) bool {
	for _, g := range groups {
		if g.Path == path {
			return true
		}
	}
	return false
}

// Action is a change to an existing session.
type Action struct {
	Action string `json:"action"`
	Group  string `json:"group"`
	// Name is the new name for a rename.
	Name string `json:"name"`
}

func (m *Manager) Act(ctx context.Context, id string, a Action) error {
	st := m.Sessions.State()
	var s *hub.SessionView
	for i := range st.Sessions {
		if st.Sessions[i].ID == id {
			s = &st.Sessions[i]
		}
	}
	if s == nil {
		return &send.Refused{Reason: send.ReasonUnknownSession, Message: "This session no longer exists in agent-manager."}
	}
	var err error
	switch a.Action {
	case "kill":
		if !s.Running {
			return refuse("%s is not running.", s.Name)
		}
		err = m.Backend.Kill(ctx, id)
	case "revive":
		if s.Running {
			return refuse("%s is already running.", s.Name)
		}
		err = m.Backend.Revive(ctx, id)
	case "archive":
		if s.Archived {
			return refuse("%s is already archived.", s.Name)
		}
		err = m.Backend.Archive(ctx, id, false)
	case "restore":
		if !s.Archived {
			return refuse("%s is not archived.", s.Name)
		}
		err = m.Backend.Archive(ctx, id, true)
	case "rename":
		name := strings.TrimSpace(a.Name)
		switch {
		case name == "":
			return refuse("The name cannot be empty.")
		case len(name) > maxName || strings.ContainsFunc(name, unicode.IsControl):
			return refuse("The name must be at most %d characters with no control characters.", maxName)
		case name == s.Name:
			return refuse("%s already has that name.", s.Name)
		}
		err = m.Backend.Rename(ctx, id, name)
	case "move":
		groups, _ := groupsIn(st, s.Source)
		if a.Group != "" && !hasGroup(groups, a.Group) {
			return refuse("Group %q does not exist.", a.Group)
		}
		if a.Group == s.Group {
			return refuse("%s is already in that group.", s.Name)
		}
		err = m.Backend.Move(ctx, id, a.Group)
	default:
		return refuse("Unknown action %q.", a.Action)
	}
	m.Sessions.Trigger()
	return err
}

// Group is a group to create or delete.
type Group struct {
	Path      string `json:"path"`
	Directory string `json:"directory"`
}

func (m *Manager) CreateGroup(ctx context.Context, g Group) error {
	g.Path = strings.Trim(strings.TrimSpace(g.Path), "/")
	if len(g.Path) > maxName || !groupPath.MatchString(g.Path) {
		return refuse("Group names use letters, digits, spaces, dots, dashes and underscores, with / for nesting.")
	}
	if hasGroup(m.Sessions.State().Groups, g.Path) {
		return refuse("Group %q already exists.", g.Path)
	}
	if g.Directory != "" {
		dir, err := m.existingDir(g.Directory)
		if err != nil {
			return err
		}
		g.Directory = dir
	}
	err := m.Backend.CreateGroup(ctx, g.Path, g.Directory)
	m.Sessions.Trigger()
	return err
}

func (m *Manager) DeleteGroup(ctx context.Context, path string) error {
	if !hasGroup(m.Sessions.State().Groups, path) {
		return refuse("Group %q does not exist.", path)
	}
	err := m.Backend.DeleteGroup(ctx, path)
	m.Sessions.Trigger()
	return err
}
