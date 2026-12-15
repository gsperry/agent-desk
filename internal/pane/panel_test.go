package pane

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/gsperry/agent-desk/internal/hub"
	"github.com/gsperry/agent-desk/internal/send"
)

// Panel screens from Claude Code 2.1.332, and from 2.1.347, which writes
// its key hints in lowercase, with server names, the provider and URLs
// made up.
func TestParsePanel(t *testing.T) {
	tests := []struct {
		file, title string
		keys        []string
		// list is a panel whose ❯ list is also read as a question.
		list bool
	}{
		{"panel-mcp.txt", "MCP servers", []string{"Up", "Down", "Enter", "Escape"}, false},
		{"panel-mcp-server.txt", "plugin:tracker:tracker", []string{"Up", "Down", "Enter", "Escape"}, true},
		{"panel-config.txt", "Settings  Status   Config   Usage   Stats", []string{"Down", "Up", "Escape"}, false},
		{"panel-help.txt", "", []string{"Left", "Right", "Escape"}, false},
		{"panel-effort.txt", "Effort", []string{"Left", "Right", "Enter", "Escape"}, false},
		{"panel-rewind.txt", "Rewind", []string{"Enter", "Escape"}, true},
		{"panel-mcp-2347.txt", "MCP servers", []string{"Up", "Down", "Enter", "Escape"}, false},
		{"panel-config-2347.txt", "Settings  Status   Config   Usage   Stats", []string{"Down", "Up", "Escape"}, false},
		{"panel-help-2347.txt", "", []string{"Left", "Right", "Escape"}, false},
		{"panel-effort-2347.txt", "Effort", []string{"Left", "Right", "Enter", "Escape"}, false},
		{"panel-rewind-2347.txt", "Rewind", []string{"Up", "Down", "Enter", "Escape"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			screen := read(t, tt.file)
			if d := Parse(screen); (d != nil) != tt.list {
				t.Fatalf("question = %+v, want one: %v", d, tt.list)
			}
			p := ParsePanel(screen)
			if p == nil {
				t.Fatal("not read as a panel")
			}
			var keys []string
			for _, h := range p.Hints {
				keys = append(keys, h.Keys...)
			}
			if !reflect.DeepEqual(keys, tt.keys) {
				t.Errorf("keys = %v, want %v (footer %q)", keys, tt.keys, p.Footer)
			}
			if tt.title != "" && p.Title != tt.title {
				t.Errorf("title = %q, want %q", p.Title, tt.title)
			}
			if p.Fingerprint == "" {
				t.Error("no fingerprint")
			}
		})
	}
}

func TestNotAPanel(t *testing.T) {
	for _, f := range []string{"idle.txt", "interrupted.txt", "agents-main.txt", "agent-quotes-dialog.txt"} {
		if p := ParsePanel(read(t, f)); p != nil {
			t.Errorf("%s read as a panel: %+v", f, p)
		}
	}
	// A footer quoted in a reply, with no panel drawn above it.
	if p := ParsePanel("⏺ The panel says:\n  ↑/↓ to navigate · Enter to view · Esc to close\n"); p != nil {
		t.Errorf("quoted footer read as a panel: %+v", p)
	}
	// The prompt's own mode line, in either case, alone or after the mode.
	for _, line := range []string{"⏵⏵ auto mode on (shift+tab to cycle) · esc to interrupt", "esc to interrupt", "Esc to interrupt"} {
		if _, ok := footerHints(line); ok {
			t.Errorf("mode line %q read as a footer", line)
		}
	}
	// A panel rule above a working prompt does not make its mode line a
	// panel footer.
	if p := ParsePanel("▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔\n  Thinking…\n  esc to interrupt\n"); p != nil {
		t.Errorf("working prompt read as a panel: %+v", p)
	}
}

// The screen shows a panel only when no question is up.
func TestScreenShowsPanel(t *testing.T) {
	a := &Answerer{Sessions: &fakeSessions{st: hub.State{Sessions: []hub.SessionView{{ID: "s1", Running: true}}}}, Reader: fakeReader{screen: read(t, "panel-mcp.txt")}}
	sc, err := a.Screen(context.Background(), "s1")
	if err != nil || sc.Panel == nil || sc.Dialog != nil {
		t.Fatalf("screen = %+v, %v", sc, err)
	}
	a.Reader = fakeReader{screen: read(t, "permission.txt")}
	if sc, _ := a.Screen(context.Background(), "s1"); sc.Panel != nil || sc.Dialog == nil {
		t.Fatalf("a question also read as a panel: %+v", sc)
	}
	// A panel's list is chosen from as a question; its footer keys stay.
	a.Reader = fakeReader{screen: read(t, "panel-mcp-server.txt")}
	if sc, _ := a.Screen(context.Background(), "s1"); sc.Panel == nil || sc.Dialog == nil || sc.Dialog.Options[0].Label != "View tools" {
		t.Fatalf("panel with a list = %+v", sc)
	}
}

func TestPanelKeys(t *testing.T) {
	mcp := read(t, "panel-mcp.txt")
	seen := ParsePanel(mcp).Fingerprint
	moved := strings.Replace(strings.Replace(mcp, "  ❯ ✔ plugin:tracker:tracker", "    ✔ plugin:tracker:tracker", 1), "    ⚠ plugin:design:design", "  ❯ ⚠ plugin:design:design", 1)
	other := read(t, "panel-mcp-server.txt")
	tests := []struct {
		name, screen, key, fingerprint string
		want                           []string
		reason                         send.Reason
	}{
		{"close", mcp, "Escape", seen, []string{"Escape"}, ""},
		{"view", mcp, "Enter", seen, []string{"Enter"}, ""},
		{"down after the cursor moved", moved, "Down", seen, []string{"Down"}, ""},
		{"a key the footer does not offer", mcp, "Space", seen, nil, reasonBadKey},
		{"a key Agent Desk never sends", mcp, "C-c", seen, nil, reasonBadKey},
		{"another panel", other, "Enter", seen, nil, reasonChanged},
		{"no fingerprint", mcp, "Escape", "", nil, reasonChanged},
		{"panel closed", read(t, "idle.txt"), "Escape", seen, nil, reasonNoDialog},
		{"a permission prompt is not a panel", read(t, "permission.txt"), "Escape", seen, nil, reasonNoDialog},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			keys := &recordKeys{}
			a := &Answerer{
				Sessions: &fakeSessions{st: hub.State{Sessions: []hub.SessionView{{ID: "s1", Running: true}}}},
				Reader:   fakeReader{screen: tt.screen},
				Keys:     keys,
			}
			err := a.Answer(context.Background(), "s1", Answer{Action: "panel", Key: tt.key, Fingerprint: tt.fingerprint})
			if tt.reason != "" {
				var refused *send.Refused
				if !errors.As(err, &refused) || refused.Reason != tt.reason || len(keys.got) != 0 {
					t.Fatalf("err = %v, keys = %v; want %s", err, keys.got, tt.reason)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(keys.got, tt.want) {
				t.Fatalf("keys = %v, err = %v; want %v", keys.got, err, tt.want)
			}
		})
	}
}
