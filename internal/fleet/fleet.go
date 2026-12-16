// Package fleet routes each session's agent-manager and tmux calls to the
// source the session belongs to. Session ids are namespaced
// (sources.Join); the router strips the source and hands the raw id to that
// source's own client, so the rest of Agent Desk never sees a prefix.
package fleet

import (
	"context"
	"fmt"
	"sync"

	"github.com/gsperry/agent-desk/internal/am"
	"github.com/gsperry/agent-desk/internal/hub"
	"github.com/gsperry/agent-desk/internal/send"
	"github.com/gsperry/agent-desk/internal/sources"
)

// Backend is everything Agent Desk asks of one agent-manager.
type Backend interface {
	am.Client
	Spawn(ctx context.Context, r am.SpawnRequest) (am.Session, error)
	Kill(ctx context.Context, id string) error
	Revive(ctx context.Context, id string) error
	Archive(ctx context.Context, id string, restore bool) error
	Rename(ctx context.Context, id, name string) error
	Move(ctx context.Context, id, group string) error
	CreateGroup(ctx context.Context, path, directory string) error
	DeleteGroup(ctx context.Context, path string) error
	Settings(ctx context.Context) ([]am.Setting, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Keys presses keys in a session's pane.
type Keys interface {
	Send(ctx context.Context, id string, keys ...string) error
}

// Conn is one source's agent-manager and tmux.
type Conn struct {
	Name    string
	Backend Backend
	Keys    Keys
}

// Status reports a non-local source's last known state.
type Status func(name string) (hub.SourceStatus, bool)

// ReasonUnavailable refuses an action on a source that is not answering.
const ReasonUnavailable send.Reason = "source_unavailable"

// Router is a Backend and Keys over every source. Calls without a session
// (groups, settings, starting the manager) go to the local source.
type Router struct {
	Local  Conn
	Status Status

	mu     sync.RWMutex
	others map[string]Conn
}

// SetConns replaces the non-local sources.
func (r *Router) SetConns(conns []Conn) {
	m := make(map[string]Conn, len(conns))
	for _, c := range conns {
		m[c.Name] = c
	}
	r.mu.Lock()
	r.others = m
	r.mu.Unlock()
}

// source finds a non-local source and refuses one that is unknown or
// unavailable, saying why.
func (r *Router) source(name string) (Conn, error) {
	r.mu.RLock()
	c, ok := r.others[name]
	r.mu.RUnlock()
	if !ok {
		return Conn{}, &send.Refused{Reason: send.ReasonUnknownSession, Message: fmt.Sprintf("There is no source named %s.", name)}
	}
	if r.Status != nil {
		if st, ok := r.Status(name); ok && st.State == hub.SourceUnavailable {
			return Conn{}, &send.Refused{Reason: ReasonUnavailable, Message: fmt.Sprintf("%s is unavailable: %s", name, st.Error)}
		}
	}
	return c, nil
}

// route finds the source of a namespaced session id and its raw id.
func (r *Router) route(id string) (Conn, string, error) {
	src, raw := sources.Split(id)
	if src == sources.Local {
		return r.Local, raw, nil
	}
	c, err := r.source(src)
	return c, raw, err
}

func (r *Router) Type(ctx context.Context, id, text string) error {
	c, raw, err := r.route(id)
	if err != nil {
		return err
	}
	return c.Backend.Type(ctx, raw, text)
}

func (r *Router) Read(ctx context.Context, id string) (string, error) {
	c, raw, err := r.route(id)
	if err != nil {
		return "", err
	}
	return c.Backend.Read(ctx, raw)
}

func (r *Router) ReadStyled(ctx context.Context, id string) (string, error) {
	c, raw, err := r.route(id)
	if err != nil {
		return "", err
	}
	return c.Backend.ReadStyled(ctx, raw)
}

// Send presses keys through the session's source's tmux.
func (r *Router) Send(ctx context.Context, id string, keys ...string) error {
	c, raw, err := r.route(id)
	if err != nil {
		return err
	}
	return c.Keys.Send(ctx, raw, keys...)
}

func (r *Router) Kill(ctx context.Context, id string) error {
	c, raw, err := r.route(id)
	if err != nil {
		return err
	}
	return c.Backend.Kill(ctx, raw)
}

func (r *Router) Revive(ctx context.Context, id string) error {
	c, raw, err := r.route(id)
	if err != nil {
		return err
	}
	return c.Backend.Revive(ctx, raw)
}

func (r *Router) Archive(ctx context.Context, id string, restore bool) error {
	c, raw, err := r.route(id)
	if err != nil {
		return err
	}
	return c.Backend.Archive(ctx, raw, restore)
}

func (r *Router) Rename(ctx context.Context, id, name string) error {
	c, raw, err := r.route(id)
	if err != nil {
		return err
	}
	return c.Backend.Rename(ctx, raw, name)
}

func (r *Router) Move(ctx context.Context, id, group string) error {
	c, raw, err := r.route(id)
	if err != nil {
		return err
	}
	return c.Backend.Move(ctx, raw, group)
}

// Spawn starts a session in the request's source and returns it with its
// namespaced id.
func (r *Router) Spawn(ctx context.Context, req am.SpawnRequest) (am.Session, error) {
	c := r.Local
	if req.Source != "" && req.Source != sources.Local {
		var err error
		if c, err = r.source(req.Source); err != nil {
			return am.Session{}, err
		}
	}
	s, err := c.Backend.Spawn(ctx, req)
	if err == nil && c.Name != sources.Local {
		s.ID = sources.Join(c.Name, s.ID)
	}
	return s, err
}

// SettingsIn reads a source's agent-manager settings; "" is local.
func (r *Router) SettingsIn(ctx context.Context, source string) ([]am.Setting, error) {
	if source == "" || source == sources.Local {
		return r.Local.Backend.Settings(ctx)
	}
	c, err := r.source(source)
	if err != nil {
		return nil, err
	}
	return c.Backend.Settings(ctx)
}

// Calls without a session go to the local agent-manager.

func (r *Router) Snapshot(ctx context.Context) (am.Snapshot, error) {
	return r.Local.Backend.Snapshot(ctx)
}

func (r *Router) StartServe(ctx context.Context) error { return r.Local.Backend.StartServe(ctx) }

func (r *Router) ProfileVar(ctx context.Context, profile, key string) (string, error) {
	return r.Local.Backend.ProfileVar(ctx, profile, key)
}

func (r *Router) CreateGroup(ctx context.Context, path, directory string) error {
	return r.Local.Backend.CreateGroup(ctx, path, directory)
}

func (r *Router) DeleteGroup(ctx context.Context, path string) error {
	return r.Local.Backend.DeleteGroup(ctx, path)
}

func (r *Router) Settings(ctx context.Context) ([]am.Setting, error) {
	return r.Local.Backend.Settings(ctx)
}

func (r *Router) SetSetting(ctx context.Context, key, value string) error {
	return r.Local.Backend.SetSetting(ctx, key, value)
}

// RawKeys is a source's way to deliver what the user types in the
// interactive terminal.
type RawKeys interface {
	Raw(ctx context.Context, id string, data []byte) error
	Paste(ctx context.Context, id, text string) error
}

func (r *Router) rawKeys(id string) (RawKeys, string, error) {
	c, raw, err := r.route(id)
	if err != nil {
		return nil, "", err
	}
	k, ok := c.Keys.(RawKeys)
	if !ok {
		return nil, "", &send.Refused{Reason: send.ReasonUnknownSession, Message: "This session's terminal cannot take typed keys."}
	}
	return k, raw, nil
}

// Raw types bytes through the session's source's tmux.
func (r *Router) Raw(ctx context.Context, id string, data []byte) error {
	k, raw, err := r.rawKeys(id)
	if err != nil {
		return err
	}
	return k.Raw(ctx, raw, data)
}

// Paste pastes through the session's source's tmux.
func (r *Router) Paste(ctx context.Context, id, text string) error {
	k, raw, err := r.rawKeys(id)
	if err != nil {
		return err
	}
	return k.Paste(ctx, raw, text)
}
