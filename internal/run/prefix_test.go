package run

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

type record struct {
	name string
	args []string
	err  error
}

func (r *record) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.name, r.args = name, args
	return nil, r.err
}

func TestPrefixed(t *testing.T) {
	prompt := `it's "quoted"; rm -rf / && echo $HOME`
	tests := []struct {
		name     string
		prefix   []string
		wantName string
		wantArgs []string
	}{
		{"no prefix", nil, "agent-manager", []string{"type", "--json", "--", "a b", prompt}},
		{"docker", []string{"docker", "exec", "-i", "ctr"}, "docker", []string{"exec", "-i", "ctr", "agent-manager", "type", "--json", "--", "a b", prompt}},
		{"one word", []string{"/usr/local/bin/wrap"}, "/usr/local/bin/wrap", []string{"agent-manager", "type", "--json", "--", "a b", prompt}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &record{}
			_, _ = Prefixed{Runner: r, Prefix: tt.prefix}.Run(context.Background(), "agent-manager", "type", "--json", "--", "a b", prompt)
			if r.name != tt.wantName || !slices.Equal(r.args, tt.wantArgs) {
				t.Fatalf("ran %q %q, want %q %q", r.name, r.args, tt.wantName, tt.wantArgs)
			}
		})
	}
}

func TestPrefixedErrors(t *testing.T) {
	_, err := Prefixed{Runner: &record{err: ErrNotFound}, Prefix: []string{"docker", "exec"}}.Run(context.Background(), "agent-manager", "snapshot")
	if err == nil || errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "docker is not installed") {
		t.Fatalf("err = %v; a missing prefix must not read as a missing agent-manager", err)
	}
	exit := &ExitError{Name: "docker", Code: 1, Stderr: "container ctr is not running"}
	_, err = Prefixed{Runner: &record{err: exit}, Prefix: []string{"docker", "exec"}}.Run(context.Background(), "agent-manager", "snapshot")
	var got *ExitError
	if !errors.As(err, &got) || got.Code != 1 || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("err = %v", err)
	}
}
