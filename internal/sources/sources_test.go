package sources

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	good := `{"pasteDir": "/tmp/pastes", "sources": [{"name": "ctrial", "prefix": ["docker", "exec", "-i", "ctrial-overseer"], "projects": "/tmp/claude/projects"}]}`
	tests := []struct {
		name string
		text string
		mode os.FileMode
		want string
	}{
		{"good", good, 0o600, ""},
		{"readable by others", good, 0o644, "readable and writable only by you"},
		{"unknown field", `{"sources": [], "extra": 1}`, 0o600, "unknown field"},
		{"bad name", `{"sources": [{"name": "Bad Name", "prefix": ["x"], "projects": "/p"}]}`, 0o600, "lowercase"},
		{"local", `{"sources": [{"name": "local", "prefix": ["x"], "projects": "/p"}]}`, 0o600, "built-in"},
		{"duplicate", `{"sources": [{"name": "a", "prefix": ["x"], "projects": "/p"}, {"name": "a", "prefix": ["x"], "projects": "/p"}]}`, 0o600, "two sources"},
		{"no prefix", `{"sources": [{"name": "a", "prefix": [], "projects": "/p"}]}`, 0o600, "prefix"},
		{"empty prefix arg", `{"sources": [{"name": "a", "prefix": ["docker", ""], "projects": "/p"}]}`, 0o600, "prefix argument"},
		{"control in prefix", `{"sources": [{"name": "a", "prefix": ["docker\n"], "projects": "/p"}]}`, 0o600, "prefix argument"},
		{"relative projects", `{"sources": [{"name": "a", "prefix": ["x"], "projects": "p"}]}`, 0o600, "absolute folder"},
		{"relative pasteDir", `{"pasteDir": "p", "sources": []}`, 0o600, "pasteDir"},
		{"not JSON", `{`, 0o600, "sources.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(dir, strings.ReplaceAll(tt.name, " ", "-")+".json")
			write(t, path, tt.text, tt.mode)
			c, err := Load(path)
			if tt.want == "" {
				if err != nil || len(c.Sources) != 1 || c.Sources[0].Prefix[3] != "ctrial-overseer" || c.PasteDir != "/tmp/pastes" {
					t.Fatalf("got %+v, %v", c, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
	if c, err := Load(filepath.Join(dir, "missing.json")); err != nil || len(c.Sources) != 0 {
		t.Fatalf("missing file: %+v %v", c, err)
	}
	path := filepath.Join(dir, "open.json")
	write(t, path, good, 0o640)
	if _, err := Load(path); !errors.Is(err, ErrNotOwnerOnly) {
		t.Fatalf("group-readable: %v", err)
	}
}

func TestJoinSplit(t *testing.T) {
	tests := []struct{ source, id, joined string }{
		{Local, "a1b2", "a1b2"},
		{"", "a1b2", "a1b2"},
		{"ctrial", "a1b2", "ctrial.a1b2"},
		{"web-2", "a1b2", "web-2.a1b2"},
	}
	for _, tt := range tests {
		if got := Join(tt.source, tt.id); got != tt.joined {
			t.Fatalf("Join(%q, %q) = %q", tt.source, tt.id, got)
		}
		src, raw := Split(tt.joined)
		want := tt.source
		if want == "" {
			want = Local
		}
		if src != want || raw != tt.id {
			t.Fatalf("Split(%q) = %q %q", tt.joined, src, raw)
		}
	}
	// Two sources with the same agent-manager id stay apart.
	if Join("a", "x1") == Join("b", "x1") || Join(Local, "x1") == Join("a", "x1") {
		t.Fatal("ids collide")
	}
}

func TestControllerKeepsLastGoodConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sources.json")
	var applied []Config
	c := &Controller{Path: path, Apply: func(cfg Config) { applied = append(applied, cfg) }}
	c.Load()
	if len(applied) != 1 || len(applied[0].Sources) != 0 {
		t.Fatalf("missing file: %+v", applied)
	}
	write(t, path, `{"sources": [{"name": "a", "prefix": ["x"], "projects": "/p"}]}`, 0o600)
	c.Load()
	write(t, path, `{"sources": [{"name": "A"}]}`, 0o600)
	c.Load()
	info := c.Info()
	if len(applied) != 2 || info.Error == "" || len(info.Config.Sources) != 1 || info.Config.Sources[0].Name != "a" {
		t.Fatalf("applied %d, info %+v", len(applied), info)
	}
}

func TestControllerExpandsBeforeChecking(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sources.json")
	write(t, path, `{"sources": [{"name": "a", "prefix": ["x"], "projects": "${FIXTURES}/p"}]}`, 0o600)
	var got Config
	c := &Controller{Path: path, Expand: func(cfg Config) Config {
		cfg.Sources[0].Projects = strings.ReplaceAll(cfg.Sources[0].Projects, "${FIXTURES}", "/fx")
		return cfg
	}, Apply: func(cfg Config) { got = cfg }}
	c.Load()
	if e := c.Info().Error; e != "" || len(got.Sources) != 1 || got.Sources[0].Projects != "/fx/p" {
		t.Fatalf("error %q, applied %+v", e, got)
	}
}
