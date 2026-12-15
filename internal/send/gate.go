// Package send delivers a human reply to an agent session through
// agent-manager, refusing when the text would land somewhere other than
// the agent's prompt.
package send

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gsperry/agent-desk/internal/hub"
)

type Reason string

const (
	ReasonUnknownSession Reason = "unknown_session"
	ReasonNotRunning     Reason = "not_running"
	ReasonStarting       Reason = "starting"
	ReasonWaiting        Reason = "waiting"
	ReasonDialog         Reason = "dialog"
	ReasonDraft          Reason = "draft"
	ReasonSubagent       Reason = "subagent_view"
	ReasonInsideSession  Reason = "inside_session"
	ReasonExited         Reason = "exited"
	ReasonEmpty          Reason = "empty"
	ReasonTooLong        Reason = "too_long"
	ReasonBusy           Reason = "busy"
)

// Refused is a send the gate stopped before anything reached the pane.
type Refused struct {
	Reason  Reason `json:"reason"`
	Message string `json:"message"`
}

func (r *Refused) Error() string { return r.Message }

// MaxBytes caps one reply. agent-manager pastes through a tmux buffer, which
// has no small limit; this keeps an accidental paste of a huge file out.
const MaxBytes = 256 << 10

// Clean normalizes line endings and removes control characters other than
// newline and tab. ESC matters most: text holding the bracketed-paste end
// sequence would close the paste early and arrive as keystrokes.
func Clean(text string) (string, *Refused) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r == utf8.RuneError || unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
	text = strings.TrimSpace(text)
	if text == "" {
		return "", &Refused{ReasonEmpty, "The message is empty."}
	}
	if len(text) > MaxBytes {
		return "", &Refused{ReasonTooLong, "The message is over 256 KB. Put the detail in a file and point the agent at it."}
	}
	return text, nil
}

// CheckStatus refuses statuses where typed text would not reach the
// agent's prompt. "waiting" is not refused here: agent-manager sets it when
// a question or permission prompt opens, and nothing resets it when the
// user declines one (Esc, "No, and tell Claude what to do differently",
// "Chat about this"), so the agent can be back at its prompt while the
// status still reads waiting. CheckWaiting decides from the screen.
func CheckStatus(s *hub.SessionView, insideSession bool) *Refused {
	switch {
	case s == nil:
		return &Refused{ReasonUnknownSession, "This session no longer exists in agent-manager."}
	case insideSession && s.Source == "":
		// Only the local agent-manager knows Agent Desk runs in one of its
		// panes; another source's types for it as usual.
		return &Refused{ReasonInsideSession, "Agent Desk is running inside an agent-manager session, where agent-manager refuses to type for you. Start it from a regular terminal."}
	case !s.Running || s.Status == "dead":
		return &Refused{ReasonNotRunning, "This session is not running. Revive it in agent-manager first."}
	case s.Status == "starting":
		return &Refused{ReasonStarting, "The agent is still starting. Try again in a moment."}
	}
	return nil
}

// CheckWaiting lets a session whose status reads waiting take text only
// when its screen shows the empty prompt box: positive evidence the
// question is gone, beyond the absence of a dialog footer.
func CheckWaiting(status, screen string) *Refused {
	if status != "waiting" || AtPrompt(screen) {
		return nil
	}
	return &Refused{ReasonWaiting, "The agent is waiting on a question or permission prompt. Choose an answer instead; text sent now would answer it."}
}

// AtPrompt reports whether the screen shows the agent's empty prompt box:
// a line holding only the prompt marker between the last two rules.
func AtPrompt(screen string) bool {
	var lines []string
	for _, l := range strings.Split(screen, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	var rules []int
	for i, l := range lines {
		if isRule(l) {
			rules = append(rules, i)
		}
	}
	if len(rules) < 2 {
		return false
	}
	for _, l := range lines[rules[len(rules)-2]+1 : rules[len(rules)-1]] {
		if strings.TrimFunc(l, func(r rune) bool { return unicode.IsSpace(r) || r == '❯' }) == "" && strings.Contains(l, "❯") {
			return true
		}
	}
	return false
}

var (
	// In any case: Claude Code 2.1.347 writes key hints in lowercase.
	dialogFooter = regexp.MustCompile(`(?i)enter to (?:confirm|select)|esc to cancel`)
	ruleLine     = regexp.MustCompile(`^\s*─{20,}\s*$`)
)

// footerLines is how far up from the bottom a dialog footer is looked for.
// Dialogs draw it at or near the bottom; agent output quoting the same
// words sits higher up.
const footerLines = 8

// menuOption is a numbered option, with the ❯ cursor when it holds it.
var menuOption = regexp.MustCompile(`^\s*(❯)?\s*\d{1,2}\.\s+\S`)

// endsInMenu reports a menu with no footer, such as the dialog that exits
// plan mode: the last lines of the screen, below any closing rules, are
// numbered options and the ❯ cursor is on one. The prompt box never ends
// that way.
func endsInMenu(lines []string) bool {
	end := len(lines)
	for end > 0 && isRule(lines[end-1]) {
		end--
	}
	count, cursor := 0, false
	for i := end - 1; i >= max(end-2*footerLines, 0); i-- {
		m := menuOption.FindStringSubmatch(lines[i])
		if m == nil {
			// An option's description sits indented under it.
			if count > 0 && strings.HasPrefix(lines[i], "       ") {
				continue
			}
			break
		}
		count++
		cursor = cursor || m[1] != ""
	}
	return count >= 2 && cursor
}

// subagentBox is the prompt while the screen shows a subagent: Claude Code
// puts a no-break space after the ❯.
var subagentBox = regexp.MustCompile(`^❯[\s\x{00a0}]+Message @\S+…$`)

// CheckPane refuses when the visible screen shows a dialog, or text already
// typed into the agent's own composer, which a paste would append to.
// exitedLine is what agent-manager prints when the agent's process ends
// and it leaves a shell in the pane.
const exitedLine = "agent-manager: agent exited"

// agentExited reports a pane whose agent has ended: agent-manager's exit
// line comes after the agent's last prompt rule, so what follows is a
// shell. agent-manager can report such a session as running and idle.
func agentExited(lines []string) bool {
	exited, rule := -1, -1
	for i, l := range lines {
		if strings.Contains(l, exitedLine) {
			exited = i
		}
		if isRule(l) {
			rule = i
		}
	}
	return exited > rule
}

// ShellExited reports a screen whose agent has exited, leaving a shell.
func ShellExited(screen string) bool {
	var lines []string
	for _, l := range strings.Split(screen, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	return agentExited(lines)
}

func CheckPane(screen string) *Refused {
	var lines []string
	for _, l := range strings.Split(screen, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if agentExited(lines) {
		return &Refused{ReasonExited, "The agent has exited and the pane is a shell, so text sent now would run as a command. Revive the session first."}
	}
	for _, l := range lines[max(len(lines)-footerLines, 0):] {
		if dialogFooter.MatchString(l) {
			return &Refused{ReasonDialog, "The session is showing a dialog. Text sent now would pick an option. Answer it in agent-manager."}
		}
	}
	if endsInMenu(lines) {
		return &Refused{ReasonDialog, "The session is showing a dialog. Text sent now would pick an option. Answer it in agent-manager."}
	}
	// The composer sits between the last two horizontal rules.
	var rules []int
	for i, l := range lines {
		if isRule(l) {
			rules = append(rules, i)
		}
	}
	if len(rules) >= 2 {
		for _, l := range lines[rules[len(rules)-2]+1 : rules[len(rules)-1]] {
			// Viewing a subagent turns the prompt into a message box for it,
			// so a reply would reach the subagent, not the agent.
			if subagentBox.MatchString(strings.TrimSpace(l)) {
				return &Refused{ReasonSubagent, "The session's screen is showing a subagent's conversation, so a reply would go to that subagent. Switch the screen back to main in agent-manager, or message the subagent from its page."}
			}
			if isDraft(l) {
				return &Refused{ReasonDraft, "There is unsent text in the session's own prompt. Sending would append to it. Clear or send it in agent-manager first."}
			}
		}
	}
	return nil
}

// isRule reports a horizontal rule: dashes alone, or Claude Code's rule
// with the session's title drawn into it ("──── s3 Fidelity ─"), which
// can be the top of the prompt box.
func isRule(l string) bool {
	if ruleLine.MatchString(l) {
		return true
	}
	t := strings.TrimSpace(l)
	return strings.HasPrefix(t, "──") && strings.Count(t, "─") >= 20 && len([]rune(t))-strings.Count(t, "─") <= 80
}

// isDraft reports a composer line holding text. Claude pads the prompt
// marker with a no-break space, so trimming must be Unicode-aware.
func isDraft(line string) bool {
	rest, ok := strings.CutPrefix(strings.TrimLeftFunc(line, unicode.IsSpace), "❯")
	return ok && strings.TrimFunc(rest, unicode.IsSpace) != ""
}

// sgrSeq is one color or style escape sequence.
var sgrSeq = regexp.MustCompile("\x1b\\[([0-9;:]*)m")

// StandIn reports a composer whose only text is drawn dim, in the styled
// screen (agent-manager read --styled): Claude Code's placeholder or a
// suggested next prompt, which typing replaces. CheckPane, reading the
// plain screen, cannot tell those from text the user typed, which Claude
// Code draws in the normal color.
func StandIn(styled string) bool {
	var lines []string
	for _, l := range strings.Split(styled, "\n") {
		if strings.TrimSpace(sgrSeq.ReplaceAllString(l, "")) != "" {
			lines = append(lines, l)
		}
	}
	var rules []int
	for i, l := range lines {
		if isRule(sgrSeq.ReplaceAllString(l, "")) {
			rules = append(rules, i)
		}
	}
	if len(rules) < 2 {
		return false
	}
	found := false
	for _, l := range lines[rules[len(rules)-2]+1 : rules[len(rules)-1]] {
		if !isDraft(sgrSeq.ReplaceAllString(l, "")) {
			continue
		}
		if !dimAfterMarker(l) {
			return false
		}
		found = true
	}
	return found
}

// dimAfterMarker reports whether every visible character after the
// prompt's ❯ is drawn dim (SGR 2, until 22 or a reset).
func dimAfterMarker(line string) bool {
	dim, seenMarker, seenText := false, false, false
	last := 0
	check := func(text string) bool {
		for _, r := range text {
			if !seenMarker {
				if r == '❯' {
					seenMarker = true
				}
				continue
			}
			if unicode.IsSpace(r) {
				continue
			}
			seenText = true
			if !dim {
				return false
			}
		}
		return true
	}
	for _, m := range sgrSeq.FindAllStringSubmatchIndex(line, -1) {
		if !check(line[last:m[0]]) {
			return false
		}
		for _, c := range strings.Split(line[m[2]:m[3]], ";") {
			switch c {
			case "2":
				dim = true
			case "22", "0", "":
				dim = false
			}
		}
		last = m[1]
	}
	return check(line[last:]) && seenText
}
