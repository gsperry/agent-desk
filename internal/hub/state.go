// Package hub keeps the live session list and fans changes out to clients.
package hub

import (
	"github.com/gsperry/agent-desk/internal/am"
	"github.com/gsperry/agent-desk/internal/grouping"
)

// State is what the sidebar renders. It is published whole on every change.
type State struct {
	ManagerAwake bool `json:"managerAwake"`
	// InsideSession is set when Agent Desk itself runs inside an agent-manager
	// pane, where agent-manager refuses to type into other sessions.
	InsideSession bool          `json:"insideSession"`
	Error         *StateError   `json:"error,omitempty"`
	Sessions      []SessionView `json:"sessions"`
	// Groups are the local agent-manager's groups; other sources list
	// theirs in Sources.
	Groups []GroupView `json:"groups"`
	// Sources are the agent-managers other than the local one, in the
	// order sources.json lists them.
	Sources []SourceStatus `json:"sources,omitempty"`
}

// SourceState is how a source's last snapshot went.
type SourceState string

const (
	SourceConnecting  SourceState = "connecting"
	SourceAvailable   SourceState = "available"
	SourceUnavailable SourceState = "unavailable"
)

// SourceStatus is one non-local source as the sidebar shows it.
type SourceStatus struct {
	Name         string      `json:"name"`
	State        SourceState `json:"state"`
	ManagerAwake bool        `json:"managerAwake"`
	// Error says why the source is unavailable.
	Error string `json:"error,omitempty"`
	// RetryAt is when the next snapshot is tried, RFC 3339.
	RetryAt string      `json:"retryAt,omitempty"`
	Groups  []GroupView `json:"groups,omitempty"`
}

// GroupView is an agent-manager group a session can be filed under.
type GroupView struct {
	Path      string `json:"path"`
	Directory string `json:"directory,omitempty"`
}

type ErrorKind string

const (
	ErrNotInstalled ErrorKind = "not_installed"
	ErrFailed       ErrorKind = "failed"
)

type StateError struct {
	Kind    ErrorKind `json:"kind"`
	Message string    `json:"message"`
}

type SessionView struct {
	// ID is agent-manager's id for a local session and <source>.<id> for
	// another source's.
	ID string `json:"id"`
	// Source names the session's source; empty is local.
	Source         string           `json:"source,omitempty"`
	Name           string           `json:"name"`
	Tool           string           `json:"tool"`
	Group          string           `json:"group"`
	Directory      string           `json:"directory"`
	Status         string           `json:"status"`
	Running        bool             `json:"running"`
	Archived       bool             `json:"archived"`
	Branch         string           `json:"branch,omitempty"`
	Environment    string           `json:"environment,omitempty"`
	AgentSessionID string           `json:"agentSessionId,omitempty"`
	Project        grouping.Project `json:"project"`
	// LastActivity is when the transcript last changed, RFC 3339.
	LastActivity string `json:"lastActivity,omitempty"`
}

func viewOf(s am.Session, p grouping.Project) SessionView {
	return SessionView{
		ID:             s.ID,
		Name:           s.Name,
		Tool:           s.Tool,
		Group:          s.Group,
		Directory:      s.Directory,
		Status:         s.Status,
		Running:        s.Running,
		Archived:       s.Archived,
		Branch:         s.Branch,
		Environment:    s.Environment,
		AgentSessionID: s.AgentSessionID,
		Project:        p,
	}
}
