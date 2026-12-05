package locate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const id = "e392f4f9-1ea2-4338-af11-af32d1ef84da"

func write(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFind(t *testing.T) {
	root := t.TempDir()
	alt := t.TempDir()
	write(t, filepath.Join(root, "projects", "-private-tmp-probe", id+".jsonl"))
	write(t, filepath.Join(alt, "projects", "-src-api", "33333333-3333-4333-8333-333333333333.jsonl"))
	profiles := map[string]string{"alt": alt}
	l := &Locator{DefaultRoot: root, Profile: func(_ context.Context, name, key string) (string, error) {
		if key != "CLAUDE_CONFIG_DIR" {
			t.Fatalf("asked for %s", key)
		}
		return profiles[name], nil
	}}
	tests := []struct {
		name, id, env, want string
		wantErr             error
	}{
		{"default root", id, "", filepath.Join(root, "projects", "-private-tmp-probe", id+".jsonl"), nil},
		{"profile root", "33333333-3333-4333-8333-333333333333", "alt", filepath.Join(alt, "projects", "-src-api", "33333333-3333-4333-8333-333333333333.jsonl"), nil},
		{"profile without the variable uses default", id, "plain", filepath.Join(root, "projects", "-private-tmp-probe", id+".jsonl"), nil},
		{"not written yet", "44444444-4444-4444-8444-444444444444", "", "", ErrNotFound},
		{"glob characters refused", "*", "", "", ErrNotFound},
		{"path traversal refused", "../../etc/passwd", "", "", ErrNotFound},
		{"empty id", "", "", "", ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := l.Find(context.Background(), tt.id, tt.env)
			if !errors.Is(err, tt.wantErr) || got != tt.want {
				t.Fatalf("got %q, %v; want %q, %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestFindFollowsMovedFile(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "projects", "a", id+".jsonl")
	write(t, first)
	l := &Locator{DefaultRoot: root}
	if got, _ := l.Find(context.Background(), id, ""); got != first {
		t.Fatalf("got %q", got)
	}
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(root, "projects", "b", id+".jsonl")
	write(t, second)
	if got, _ := l.Find(context.Background(), id, ""); got != second {
		t.Fatalf("stale cache: got %q", got)
	}
}

func TestFindPrefersNewest(t *testing.T) {
	root := t.TempDir()
	older := filepath.Join(root, "projects", "a", id+".jsonl")
	newer := filepath.Join(root, "projects", "b", id+".jsonl")
	write(t, older)
	write(t, newer)
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(older, past, past); err != nil {
		t.Fatal(err)
	}
	l := &Locator{DefaultRoot: root}
	if got, _ := l.Find(context.Background(), id, ""); got != newer {
		t.Fatalf("got %q, want newest", got)
	}
}

// A conversation that later appears under a second project directory is
// found there once the cached path is rechecked.
func TestFindRechecksForANewerCopy(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "projects", "a", id+".jsonl")
	write(t, first)
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(first, past, past); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	l := &Locator{DefaultRoot: root, now: func() time.Time { return now }}
	if got, _ := l.Find(context.Background(), id, ""); got != first {
		t.Fatalf("got %q", got)
	}
	second := filepath.Join(root, "projects", "b", id+".jsonl")
	write(t, second)
	if got, _ := l.Find(context.Background(), id, ""); got != first {
		t.Fatalf("cache not used: got %q", got)
	}
	now = now.Add(recheck)
	if got, _ := l.Find(context.Background(), id, ""); got != second {
		t.Fatalf("newer copy not found: got %q", got)
	}
}

// A profile that cannot be read is not asked about again on every lookup.
func TestFailedProfileIsRetriedLater(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "projects", "a", id+".jsonl"))
	calls := 0
	now := time.Now()
	l := &Locator{DefaultRoot: root, now: func() time.Time { return now }, Profile: func(context.Context, string, string) (string, error) {
		calls++
		return "", errors.New("agent-manager env show failed")
	}}
	for range 5 {
		l.found = nil
		if _, err := l.Find(context.Background(), id, "broken"); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("profile asked %d times", calls)
	}
	now = now.Add(profileRetry)
	l.found = nil
	if _, err := l.Find(context.Background(), id, "broken"); err != nil || calls != 2 {
		t.Fatalf("calls = %d, err = %v", calls, err)
	}
}

func TestFindInSource(t *testing.T) {
	local := t.TempDir()
	ctr := t.TempDir()
	id := "11111111-2222-4333-8444-555555555555"
	write := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	localPath := filepath.Join(local, "projects", "-Users-me-x", id+".jsonl")
	ctrPath := filepath.Join(ctr, "-work-x", id+".jsonl")
	write(localPath)
	write(ctrPath)
	profiled := false
	l := &Locator{DefaultRoot: local, Profile: func(context.Context, string, string) (string, error) {
		profiled = true
		return "/inside/the/container", nil
	}}
	l.SetSources(map[string]string{"ctr": ctr})
	if got, err := l.FindIn(context.Background(), "", id, ""); err != nil || got != localPath {
		t.Fatalf("local: %q %v", got, err)
	}
	if got, err := l.FindIn(context.Background(), "ctr", id, "work"); err != nil || got != ctrPath {
		t.Fatalf("ctr: %q %v", got, err)
	}
	if profiled {
		t.Fatal("a container session's profile was looked up on the Mac")
	}
	if _, err := l.FindIn(context.Background(), "gone", id, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown source: %v", err)
	}
}
