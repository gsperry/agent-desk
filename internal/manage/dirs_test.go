package manage

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSubdirs(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{"Projects/api", "Projects/web", "Projects/.cache", "Documents", ".config", outside} {
		p := d
		if !filepath.IsAbs(d) {
			p = filepath.Join(home, d)
		}
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "Projects", "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A link to a folder in home is listed; one that leaves home is listed
	// by name, but cannot be browsed.
	if err := os.Symlink(filepath.Join(home, "Documents"), filepath.Join(home, "Projects", "docs")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(home, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	m := &Manager{Home: home}
	tests := []struct {
		dir     string
		want    []string
		refused bool
	}{
		{"~/", []string{"Documents", "elsewhere", "Projects"}, false},
		{"~", []string{"Documents", "elsewhere", "Projects"}, false},
		{"~/Projects/", []string{"api", "docs", "web"}, false},
		{"~/Projects", []string{"api", "docs", "web"}, false},
		{filepath.Join(home, "Projects") + "/", []string{"api", "docs", "web"}, false},
		{"~/Projects/docs/", []string{}, false},
		{"~/missing/", []string{}, false},
		{"~/../", nil, true},
		{"~/elsewhere/", nil, true},
		{outside, nil, true},
		{"/", nil, true},
		{"relative/path", nil, true},
	}
	for _, tt := range tests {
		got, err := m.Subdirs(tt.dir)
		if tt.refused {
			if reason(err) == "" {
				t.Errorf("%s: err = %v, want a refusal", tt.dir, err)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %v, %v; want %v", tt.dir, got, err, tt.want)
		}
	}
}

// ~/ in a new session's directory is the same home the listing uses.
func TestHomeExpansion(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "Projects", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &Manager{Home: home}
	for _, in := range []string{"~/Projects/api", "~/Projects/api/"} {
		if got, err := m.existingDir(in); err != nil || got != filepath.Join(home, "Projects", "api") {
			t.Errorf("%s: %q, %v", in, got, err)
		}
	}
	if got, err := m.existingDir("~/"); err != nil || got != home {
		t.Errorf("~/: %q, %v", got, err)
	}
}
