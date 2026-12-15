package pane

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"time"
	"unicode/utf8"

	"github.com/gsperry/agent-desk/internal/hub"
	"github.com/gsperry/agent-desk/internal/send"
)

// RawKeys carries what the user types in the interactive terminal to a
// session's pane.
type RawKeys interface {
	// Raw sends bytes as if typed, escape sequences included.
	Raw(ctx context.Context, id string, data []byte) error
	// Paste pastes text as one bracketed paste, so its newlines do not
	// press Enter.
	Paste(ctx context.Context, id, text string) error
}

// Interactive is one batch of input from the interactive terminal.
type Interactive struct {
	Data  string `json:"data"`
	Paste bool   `json:"paste,omitempty"`
	// Shell confirms typing into a pane whose agent has exited, where the
	// keys run as shell commands.
	Shell bool `json:"shell,omitempty"`
}

const (
	// MaxKeys bounds one batch of typed keys; MaxPaste one paste.
	MaxKeys  = 4 << 10
	MaxPaste = 64 << 10
	// shellCheckEvery is how long a check that the agent is still running
	// is trusted, so not every keystroke reads the screen.
	shellCheckEvery = 2 * time.Second
)

// ReasonExitedShell refuses typing into a pane that has dropped to a shell
// until the user confirms.
const ReasonExitedShell send.Reason = "exited_shell"

type shellCheck struct {
	at     time.Time
	exited bool
}

// Type sends a batch from the interactive terminal: under the session's
// lock, and, when the pane has dropped to a shell, only once the user has
// confirmed. Nothing is logged.
func (a *Answerer) Type(ctx context.Context, id string, in Interactive) error {
	raw, ok := a.Keys.(RawKeys)
	if !ok {
		return &send.Refused{Reason: send.ReasonUnknownSession, Message: "This session's terminal cannot take typed keys."}
	}
	limit := MaxKeys
	if in.Paste {
		limit = MaxPaste
	}
	if in.Data == "" || len(in.Data) > limit || !utf8.ValidString(in.Data) {
		return &send.Refused{Reason: send.ReasonTooLong, Message: fmt.Sprintf("Typed input must be 1 to %d bytes of text.", limit)}
	}
	if refused := runningSession(a.Sessions.State(), id); refused != nil {
		return refused
	}
	release, refused := a.lock(id)
	if refused != nil {
		return refused
	}
	defer release()
	if !in.Shell {
		exited, err := a.shellExited(ctx, id)
		if err != nil {
			return err
		}
		if exited {
			return &send.Refused{Reason: ReasonExitedShell, Message: "The agent has exited and this pane is a shell, so keys typed here run as shell commands."}
		}
	}
	if in.Paste {
		return raw.Paste(ctx, id, in.Data)
	}
	return raw.Raw(ctx, id, []byte(in.Data))
}

func runningSession(st hub.State, id string) *send.Refused {
	for _, s := range st.Sessions {
		if s.ID == id {
			if !s.Running {
				return &send.Refused{Reason: send.ReasonNotRunning, Message: "This session is not running. Revive it first."}
			}
			return nil
		}
	}
	return &send.Refused{Reason: send.ReasonUnknownSession, Message: "This session no longer exists in agent-manager."}
}

// shellExited reads the screen at most every shellCheckEvery per session.
func (a *Answerer) shellExited(ctx context.Context, id string) (bool, error) {
	now := time.Now()
	a.shellMu.Lock()
	c, ok := a.shells[id]
	a.shellMu.Unlock()
	if ok && now.Sub(c.at) < shellCheckEvery {
		return c.exited, nil
	}
	screen, err := a.Reader.Read(ctx, id)
	if err != nil {
		return false, fmt.Errorf("could not read the session's screen, so nothing was typed: %w", err)
	}
	exited := send.ShellExited(screen)
	a.shellMu.Lock()
	if a.shells == nil {
		a.shells = map[string]shellCheck{}
	}
	a.shells[id] = shellCheck{now, exited}
	a.shellMu.Unlock()
	return exited, nil
}

func (k TmuxKeys) target(id string) (string, error) {
	if !validID.MatchString(id) {
		return "", fmt.Errorf("invalid session id %q", id)
	}
	return "=am_" + id + ":.0", nil
}

// Raw sends bytes through send-keys -H, each byte as a hex key, exactly
// as a terminal would deliver them.
func (k TmuxKeys) Raw(ctx context.Context, id string, data []byte) error {
	t, err := k.target(id)
	if err != nil {
		return err
	}
	args := make([]string, 0, 7+len(data))
	args = append(args, "-L", "agentmgr", "send-keys", "-t", t, "-H")
	for _, b := range data {
		args = append(args, hex.EncodeToString([]byte{b}))
	}
	_, err = k.Runner.Run(ctx, "tmux", args...)
	return err
}

// Paste loads the text into a buffer of its own and pastes it with -p, a
// bracketed paste when the agent asked for one, then deletes the buffer.
func (k TmuxKeys) Paste(ctx context.Context, id, text string) error {
	t, err := k.target(id)
	if err != nil {
		return err
	}
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return err
	}
	name := "agentdesk-" + hex.EncodeToString(b[:])
	if _, err := k.Runner.Run(ctx, "tmux", "-L", "agentmgr", "set-buffer", "-b", name, "--", text); err != nil {
		return err
	}
	if _, err := k.Runner.Run(ctx, "tmux", "-L", "agentmgr", "paste-buffer", "-p", "-d", "-b", name, "-t", t); err != nil {
		_, _ = k.Runner.Run(ctx, "tmux", "-L", "agentmgr", "delete-buffer", "-b", name)
		return err
	}
	return nil
}

// Raw records typed bytes in fixture mode as "<id> raw <hex>".
func (k FileKeys) Raw(_ context.Context, id string, data []byte) error {
	return k.record(id, "raw "+hex.EncodeToString(data))
}

// Paste records a paste in fixture mode as "<id> paste <quoted text>".
func (k FileKeys) Paste(_ context.Context, id, text string) error {
	return k.record(id, fmt.Sprintf("paste %q", text))
}

func (k FileKeys) record(id, line string) error {
	if !validID.MatchString(id) {
		return fmt.Errorf("invalid session id %q", id)
	}
	f, err := os.OpenFile(k.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "%s %s\n", id, line)
	return err
}
