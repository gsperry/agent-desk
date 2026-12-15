package pane

import (
	"regexp"
	"strings"
)

// Panel is a full-screen view a slash command opens, such as /mcp,
// /config or /permissions. agent-manager reports the session as idle while
// one is open, so the screen is the only sign of it. Claude Code draws a
// rule of ▔ across its top and ends it with a footer of key hints
// ("↑/↓ to navigate · Enter to view · Esc to close"); the hints say which
// keys the panel takes.
type Panel struct {
	// Title is the panel's first line, such as "MCP servers".
	Title  string `json:"title,omitempty"`
	Footer string `json:"footer"`
	Hints  []Hint `json:"hints"`
	// Fingerprint identifies the panel as drawn, apart from its cursor, so a
	// key pressed for one panel never lands on another.
	Fingerprint string `json:"fingerprint"`
}

// Hint is one footer entry, such as "Enter to view", with the keys it
// presses. A hint Agent Desk does not press (a letter shortcut, a search
// box) has no keys.
type Hint struct {
	Label string   `json:"label"`
	Keys  []string `json:"keys,omitempty"`
}

var (
	panelTop = regexp.MustCompile(`^\s*▔{10,}\s*$`)
	hintPart = regexp.MustCompile(`^(\S{1,12}) to (\S.*)$`)
)

// hintKeys are the footer key names Agent Desk presses, as tmux keys,
// keyed in lowercase: Claude Code 2.1.347 writes "enter" and "esc",
// earlier versions "Enter" and "Esc".
var hintKeys = map[string][]string{
	"↑/↓":   {"Up", "Down"},
	"↑":     {"Up"},
	"↓":     {"Down"},
	"←/→":   {"Left", "Right"},
	"←":     {"Left"},
	"→":     {"Right"},
	"enter": {"Enter"},
	"esc":   {"Escape"},
	"space": {"Space"},
	"tab":   {"Tab"},
}

// panelFooterLines is how far up from the bottom the footer is looked for:
// below it Claude Code may draw the prompt's rule and mode line.
const panelFooterLines = 4

// ParsePanel finds a panel on a plain-text screen, or returns nil. A
// permission prompt or a question the agent asks draws no ▔ rule, so it is
// never a panel.
func ParsePanel(screen string) *Panel {
	lines, _ := nonBlank(screen)
	footer := -1
	var hints []Hint
	for i := len(lines) - 1; i >= max(len(lines)-panelFooterLines, 0); i-- {
		if h, ok := footerHints(lines[i]); ok {
			footer, hints = i, h
			break
		}
	}
	if footer < 0 {
		return nil
	}
	top := -1
	for i := footer - 1; i >= 0; i-- {
		if panelTop.MatchString(lines[i]) {
			top = i
			break
		}
	}
	if top < 0 {
		return nil
	}
	p := &Panel{Footer: strings.TrimSpace(lines[footer]), Hints: hints, Fingerprint: fingerprint(lines[top : footer+1])}
	if top+1 < footer {
		p.Title = strings.TrimSpace(lines[top+1])
	}
	return p
}

// footerHints reads a panel footer: entries joined by " · ", each "<key>
// to <action>", one of them an Esc. The prompt's own mode line ("esc to
// interrupt") is not one.
func footerHints(line string) ([]Hint, bool) {
	parts := strings.Split(strings.TrimSpace(line), " · ")
	hints := make([]Hint, 0, len(parts))
	esc := false
	for _, part := range parts {
		m := hintPart.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil {
			return nil, false
		}
		key := strings.ToLower(m[1])
		if key == "esc" {
			// The prompt's mode line while the agent works.
			if strings.HasPrefix(m[2], "interrupt") {
				return nil, false
			}
			esc = true
		}
		hints = append(hints, Hint{Label: strings.TrimSpace(part), Keys: hintKeys[key]})
	}
	return hints, esc
}

// takes reports whether the panel's footer offers key.
func (p *Panel) takes(key string) bool {
	for _, h := range p.Hints {
		for _, k := range h.Keys {
			if k == key {
				return true
			}
		}
	}
	return false
}
