package pane

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/gsperry/agent-desk/internal/hub"
	"github.com/gsperry/agent-desk/internal/run"
	"github.com/gsperry/agent-desk/internal/send"
)

// AllowedKeys are the only keys Agent Desk sends to an agent's pane. Left
// and Right move between the questions of a multi-question prompt, and are
// sent only by a step answer. C-u clears a question's text field before a
// new answer is typed into it, and is sent only by a text answer. x stops
// the subagent selected in Claude Code's agent list, and is sent only by
// StopAgent once the list's hint offers "x to stop". s applies a model
// choice to the session only, and is sent only by SetModel once the
// picker's footer offers "s to use this session only". Space and Tab are
// pressed only in a panel whose footer offers them (see Panel).
var AllowedKeys = map[string]bool{"Up": true, "Down": true, "Enter": true, "Escape": true, "Left": true, "Right": true, "C-u": true, "x": true, "s": true, "Space": true, "Tab": true}

// pressKeys are the keys a key answer may press.
var pressKeys = map[string]bool{"Up": true, "Down": true, "Enter": true, "Escape": true}

// stepKeys move to the previous or next question.
var stepKeys = map[string]bool{"Left": true, "Right": true}

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Keys presses named keys in a session's agent pane.
type Keys interface {
	Send(ctx context.Context, id string, keys ...string) error
}

// TmuxKeys sends keys through agent-manager's tmux server. Every call names
// the agentmgr socket and pane 0, which agent-manager keeps as the agent.
// The = makes tmux match the session name exactly: without it, a session
// that just ended would fall back to another whose name starts the same.
type TmuxKeys struct {
	Runner run.Runner
}

func (k TmuxKeys) Send(ctx context.Context, id string, keys ...string) error {
	if err := checkKeys(id, keys); err != nil {
		return err
	}
	args := append([]string{"-L", "agentmgr", "send-keys", "-t", "=am_" + id + ":.0"}, keys...)
	_, err := k.Runner.Run(ctx, "tmux", args...)
	return err
}

// FileKeys records key presses in a file, for fixture mode.
type FileKeys struct {
	Path string
}

func (k FileKeys) Send(_ context.Context, id string, keys ...string) error {
	if err := checkKeys(id, keys); err != nil {
		return err
	}
	f, err := os.OpenFile(k.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "%s %s\n", id, strings.Join(keys, " "))
	return err
}

func checkKeys(id string, keys []string) error {
	if !validID.MatchString(id) {
		return fmt.Errorf("invalid session id %q", id)
	}
	for _, key := range keys {
		if !AllowedKeys[key] {
			return fmt.Errorf("key %q is not allowed", key)
		}
	}
	return nil
}

type Sessions interface {
	State() hub.State
	Trigger()
}

type Reader interface {
	Read(ctx context.Context, id string) (string, error)
	ReadStyled(ctx context.Context, id string) (string, error)
}

// Screen is what the live pane shows: a question when one is up, and a
// panel a slash command opened, if any. A panel can hold a list read as a
// question (the actions for one MCP server, the points /rewind offers), so
// both can be set; the list is chosen from as a question, and the footer's
// keys are pressed as the panel's.
type Screen struct {
	Text   string  `json:"text"`
	Dialog *Dialog `json:"dialog,omitempty"`
	Panel  *Panel  `json:"panel,omitempty"`
}

// Answer is a reply to a dialog: choose an option by index, confirming its
// label still matches; answer a text option with text; press one allowed
// key; or step to the previous or next question (Key Left or Right). A
// panel action presses one key a panel's footer offers.
type Answer struct {
	Action string `json:"action"`
	Index  int    `json:"index"`
	Label  string `json:"label"`
	Key    string `json:"key"`
	Text   string `json:"text,omitempty"`
	// Fingerprint is the dialog's fingerprint as the user saw it. Answers
	// that confirm, cancel or type need it to match the screen now.
	Fingerprint string `json:"fingerprint"`
}

// sameDialog refuses an answer given for a dialog other than the one on
// screen.
func sameDialog(d *Dialog, ans Answer) *send.Refused {
	if ans.Fingerprint == "" || d.Fingerprint != ans.Fingerprint {
		return &send.Refused{Reason: reasonChanged, Message: "The question on screen changed. Check it again before answering."}
	}
	return nil
}

// Typer submits text in a session's pane. It is agent-manager type.
type Typer interface {
	Type(ctx context.Context, id, text string) error
}

// maxAnswerText bounds a typed answer.
const maxAnswerText = 2000

const (
	reasonNoDialog send.Reason = "no_dialog"
	reasonChanged  send.Reason = "changed"
	reasonFree     send.Reason = "free_option"
	reasonBadKey   send.Reason = "bad_key"
	reasonBadText  send.Reason = "bad_text"
	reasonNotBusy  send.Reason = "not_working"
	reasonAsking   send.Reason = "asking"
)

type Answerer struct {
	Sessions Sessions
	Reader   Reader
	Keys     Keys
	// Typer enters text answers; nil refuses them.
	Typer Typer
	// Pause waits between reads of a changing screen; nil waits for real.
	// Tests replace it.
	Pause func(time.Duration)
	// Locks is shared with the reply sender, so only one flow drives a
	// session's terminal at a time; nil keeps one of its own.
	Locks *send.Locks

	once sync.Once
	// shells caches whether a session's pane has dropped to a shell, for
	// the interactive terminal.
	shellMu sync.Mutex
	shells  map[string]shellCheck
}

// lock takes the session's terminal for one flow. The release must run
// when the flow ends.
func (a *Answerer) lock(id string) (func(), *send.Refused) {
	a.once.Do(func() {
		if a.Locks == nil {
			a.Locks = &send.Locks{}
		}
	})
	if !a.Locks.Claim(id) {
		return nil, send.Busy()
	}
	return func() { a.Locks.Release(id) }, nil
}

// screenLines is how much of the screen the live pane shows.
const screenLines = 40

func (a *Answerer) Screen(ctx context.Context, id string) (Screen, error) {
	if refused := a.check(id); refused != nil {
		return Screen{}, refused
	}
	text, err := a.Reader.Read(ctx, id)
	if err != nil {
		return Screen{}, err
	}
	d := Parse(text)
	if d != nil && len(d.Steps) >= 2 {
		// Which question is showing is drawn only in color.
		if styled, err := a.Reader.ReadStyled(ctx, id); err == nil {
			if i := currentStep(styled, d.Steps); i >= 0 {
				d.Steps[i].Current = true
			}
		}
	}
	return Screen{Text: tail(text, screenLines), Dialog: d, Panel: ParsePanel(text)}, nil
}

// Styled returns the whole screen with its color escape sequences, for a
// read-only terminal view.
func (a *Answerer) Styled(ctx context.Context, id string) (string, error) {
	if refused := a.check(id); refused != nil {
		return "", refused
	}
	return a.Reader.ReadStyled(ctx, id)
}

func (a *Answerer) Answer(ctx context.Context, id string, ans Answer) error {
	if refused := a.check(id); refused != nil {
		return refused
	}
	release, refused := a.lock(id)
	if refused != nil {
		return refused
	}
	defer release()
	var keys []string
	switch ans.Action {
	case "key":
		if !pressKeys[ans.Key] {
			return &send.Refused{Reason: reasonBadKey, Message: fmt.Sprintf("Key %q is not one Agent Desk sends.", ans.Key)}
		}
		// A key answers a question on screen; with none, Escape would
		// interrupt the agent, which is Interrupt's job and level.
		text, err := a.Reader.Read(ctx, id)
		if err != nil {
			return fmt.Errorf("could not read the session's screen, so nothing was pressed: %w", err)
		}
		d := Parse(text)
		if d == nil {
			return &send.Refused{Reason: reasonNoDialog, Message: "The session is no longer showing a question."}
		}
		if refused := sameDialog(d, ans); refused != nil {
			return refused
		}
		keys = []string{ans.Key}
	case "choose":
		// The screen is read again so a dialog that changed since the
		// reader saw it is not answered with the wrong option.
		text, err := a.Reader.Read(ctx, id)
		if err != nil {
			return fmt.Errorf("could not read the session's screen, so nothing was pressed: %w", err)
		}
		d := Parse(text)
		if d == nil || len(d.Options) == 0 {
			return &send.Refused{Reason: reasonNoDialog, Message: "The session is no longer showing a choice."}
		}
		if refused := sameDialog(d, ans); refused != nil {
			return refused
		}
		if ans.Index < 0 || ans.Index >= len(d.Options) || d.Options[ans.Index].Label != ans.Label {
			return &send.Refused{Reason: reasonChanged, Message: "The choice on screen changed. Check it again before answering."}
		}
		// The arrow keys start from the cursor; a list with none drawn is
		// not a menu that is asking.
		if !d.hasCursor() {
			return &send.Refused{Reason: reasonChanged, Message: "Agent Desk cannot see which option is selected, so nothing was pressed. Answer in the terminal."}
		}
		// A typed answer in a question that takes several is ticked and
		// unticked like the other answers; any other text field takes text.
		if o := d.Options[ans.Index]; o.Free && !(d.Multi && o.Text != "") {
			return &send.Refused{Reason: reasonFree, Message: "That option takes text. Type your answer and send it."}
		}
		keys = d.Moves(ans.Index)
	case "step":
		if !stepKeys[ans.Key] {
			return &send.Refused{Reason: reasonBadKey, Message: fmt.Sprintf("Key %q does not move between questions.", ans.Key)}
		}
		text, err := a.Reader.Read(ctx, id)
		if err != nil {
			return fmt.Errorf("could not read the session's screen, so nothing was pressed: %w", err)
		}
		d := Parse(text)
		if d == nil || len(d.Steps) < 2 {
			return &send.Refused{Reason: reasonNoDialog, Message: "The session is no longer showing a prompt with several questions."}
		}
		keys = d.stepKeys(ans.Key, 1)
	case "tab":
		k, err := a.tabKeys(ctx, id, ans)
		if err != nil {
			return err
		}
		keys = k
	case "text":
		err := a.answerText(ctx, id, ans)
		a.Sessions.Trigger()
		return err
	case "panel":
		k, err := a.panelKey(ctx, id, ans)
		if err != nil {
			return err
		}
		keys = k
	default:
		return &send.Refused{Reason: reasonBadKey, Message: "Unknown answer."}
	}
	if len(keys) == 0 {
		// Already showing the question asked for.
		return nil
	}
	err := a.Keys.Send(ctx, id, keys...)
	a.Sessions.Trigger()
	return err
}

// panelKey presses one key in a panel a slash command opened: only a key
// its footer offers, and only on the panel the user saw.
func (a *Answerer) panelKey(ctx context.Context, id string, ans Answer) ([]string, error) {
	text, err := a.Reader.Read(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("could not read the session's screen, so nothing was pressed: %w", err)
	}
	p := ParsePanel(text)
	if p == nil {
		return nil, &send.Refused{Reason: reasonNoDialog, Message: "The panel is no longer open."}
	}
	if ans.Fingerprint == "" || p.Fingerprint != ans.Fingerprint {
		return nil, &send.Refused{Reason: reasonChanged, Message: "The panel on screen changed. Check it again before pressing a key."}
	}
	if !p.takes(ans.Key) {
		return nil, &send.Refused{Reason: reasonBadKey, Message: fmt.Sprintf("This panel does not offer %q.", ans.Key)}
	}
	return []string{ans.Key}, nil
}

// tabKeys moves to the question at ans.Index, whose label must be
// ans.Label, from the one showing, read from the screen's colors.
func (a *Answerer) tabKeys(ctx context.Context, id string, ans Answer) ([]string, error) {
	text, err := a.Reader.Read(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("could not read the session's screen, so nothing was pressed: %w", err)
	}
	d := Parse(text)
	if d == nil || len(d.Steps) < 2 {
		return nil, &send.Refused{Reason: reasonNoDialog, Message: "The session is no longer showing a prompt with several questions."}
	}
	if ans.Index < 0 || ans.Index >= len(d.Steps) || d.Steps[ans.Index].Label != ans.Label {
		return nil, &send.Refused{Reason: reasonChanged, Message: "The questions on screen changed. Check them again."}
	}
	styled, err := a.Reader.ReadStyled(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("could not read the session's screen, so nothing was pressed: %w", err)
	}
	cur := currentStep(styled, d.Steps)
	if cur < 0 {
		return nil, &send.Refused{Reason: reasonChanged, Message: "Agent Desk cannot tell which question is showing. Use Previous question or Next question."}
	}
	switch {
	case ans.Index < cur:
		return d.stepKeys("Left", cur-ans.Index), nil
	case ans.Index > cur:
		return d.stepKeys("Right", ans.Index-cur), nil
	}
	return nil, nil
}

// answerText answers a text option: it moves the selection onto the option,
// which makes it Claude Code's text field, confirms on a fresh screen that
// the field is selected, then submits the text with agent-manager type.
// Each step reads the screen again and stops if the dialog changed.
func (a *Answerer) answerText(ctx context.Context, id string, ans Answer) error {
	if a.Typer == nil {
		return &send.Refused{Reason: reasonBadText, Message: "Typed answers are not available."}
	}
	text := strings.TrimSpace(ans.Text)
	switch {
	case text == "":
		return &send.Refused{Reason: reasonBadText, Message: "Type an answer first."}
	case len(text) > maxAnswerText:
		return &send.Refused{Reason: reasonBadText, Message: fmt.Sprintf("Answers are limited to %d characters.", maxAnswerText)}
	case strings.ContainsFunc(text, unicode.IsControl):
		return &send.Refused{Reason: reasonBadText, Message: "A typed answer is one line, without control characters."}
	}
	d, err := a.dialog(ctx, id)
	if err != nil {
		return err
	}
	if refused := sameDialog(d, ans); refused != nil {
		return refused
	}
	if !d.hasCursor() {
		return &send.Refused{Reason: reasonChanged, Message: "Agent Desk cannot see which option is selected, so nothing was typed. Answer in the terminal."}
	}
	if ans.Index < 0 || ans.Index >= len(d.Options) || d.Options[ans.Index].Label != ans.Label || !d.Options[ans.Index].Free {
		return &send.Refused{Reason: reasonChanged, Message: "The choice on screen changed. Check it again before answering."}
	}
	moves := d.Moves(ans.Index)
	if moves = moves[:len(moves)-1]; len(moves) > 0 {
		if err := a.Keys.Send(ctx, id, moves...); err != nil {
			return err
		}
	}
	after, err := a.dialog(ctx, id)
	if err != nil {
		return err
	}
	if ans.Index >= len(after.Options) || !after.Options[ans.Index].Selected || !after.Options[ans.Index].Free || after.Options[ans.Index].Label != ans.Label {
		return &send.Refused{Reason: reasonChanged, Message: "The text field did not become active, so nothing was typed. Check the terminal."}
	}
	// A field that already holds an answer, as after going back to the
	// question, is cleared first; typing would add to the old text.
	if after.Options[ans.Index].Text != "" {
		if err := a.Keys.Send(ctx, id, "C-u"); err != nil {
			return err
		}
		cleared, err := a.dialog(ctx, id)
		if err != nil {
			return err
		}
		if ans.Index >= len(cleared.Options) || !cleared.Options[ans.Index].Selected || !cleared.Options[ans.Index].Free || cleared.Options[ans.Index].Text != "" {
			return &send.Refused{Reason: reasonChanged, Message: "The earlier answer could not be cleared, so nothing was typed. Check the terminal."}
		}
	}
	if err := a.Typer.Type(ctx, id, text); err != nil {
		return err
	}
	if after.Multi {
		return a.tickTyped(ctx, id, ans.Index)
	}
	return nil
}

// tickTyped makes sure a typed answer in a question that takes several
// answers is ticked. Typing ticks the field and Enter toggles it, so the
// Enter that agent-manager type sends after the text leaves it unticked,
// and the answer would be left out. It is pressed once more, then checked.
func (a *Answerer) tickTyped(ctx context.Context, id string, index int) error {
	typed, err := a.dialog(ctx, id)
	if err != nil {
		return err
	}
	if index >= len(typed.Options) || !typed.Options[index].Free || typed.Options[index].Text == "" || !typed.Options[index].Selected {
		return &send.Refused{Reason: reasonChanged, Message: "Your answer was typed, but the question changed before it could be ticked. Check the terminal."}
	}
	if typed.Options[index].Checked != nil && *typed.Options[index].Checked {
		return nil
	}
	if err := a.Keys.Send(ctx, id, "Enter"); err != nil {
		return err
	}
	ticked, err := a.dialog(ctx, id)
	if err != nil {
		return err
	}
	if index >= len(ticked.Options) || ticked.Options[index].Checked == nil || !*ticked.Options[index].Checked {
		return &send.Refused{Reason: reasonChanged, Message: "Your answer was typed but is not ticked. Tick it before Next."}
	}
	return nil
}

// dialog reads the screen and parses the dialog on it.
func (a *Answerer) dialog(ctx context.Context, id string) (*Dialog, error) {
	text, err := a.Reader.Read(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("could not read the session's screen, so nothing was entered: %w", err)
	}
	d := Parse(text)
	if d == nil || len(d.Options) == 0 {
		return nil, &send.Refused{Reason: reasonNoDialog, Message: "The session is no longer showing a choice."}
	}
	return d, nil
}

// Interrupt presses Escape in a working session, as Esc does in Claude
// Code: the agent stops its current turn and waits for a prompt. It is
// refused unless the session is working, and while a question is on
// screen, which Escape would cancel instead.
func (a *Answerer) Interrupt(ctx context.Context, id string) error {
	if refused := a.check(id); refused != nil {
		return refused
	}
	release, refused := a.lock(id)
	if refused != nil {
		return refused
	}
	defer release()
	for _, s := range a.Sessions.State().Sessions {
		if s.ID == id && s.Status != "working" {
			return &send.Refused{Reason: reasonNotBusy, Message: "The session is not working, so there is nothing to interrupt."}
		}
	}
	text, err := a.Reader.Read(ctx, id)
	if err != nil {
		return fmt.Errorf("could not read the session's screen, so nothing was pressed: %w", err)
	}
	if Parse(text) != nil {
		return &send.Refused{Reason: reasonAsking, Message: "The session is asking a question. Answer or cancel it instead."}
	}
	err = a.Keys.Send(ctx, id, "Escape")
	a.Sessions.Trigger()
	return err
}

func (a *Answerer) check(id string) *send.Refused {
	for _, s := range a.Sessions.State().Sessions {
		if s.ID != id {
			continue
		}
		if !s.Running {
			return &send.Refused{Reason: send.ReasonNotRunning, Message: "This session is not running."}
		}
		return nil
	}
	return &send.Refused{Reason: send.ReasonUnknownSession, Message: "This session no longer exists in agent-manager."}
}

func tail(text string, n int) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
