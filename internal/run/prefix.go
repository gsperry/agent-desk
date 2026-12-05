package run

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Prefixed runs every command through a fixed argument list, such as
// docker exec -i <container> or, later, ssh <host>. The command and its
// arguments follow the prefix as separate arguments; nothing is joined
// into a string or passed to a shell.
type Prefixed struct {
	Runner Runner
	Prefix []string
}

func (p Prefixed) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if len(p.Prefix) == 0 {
		return p.Runner.Run(ctx, name, args...)
	}
	argv := make([]string, 0, len(p.Prefix)-1+1+len(args))
	argv = append(argv, p.Prefix[1:]...)
	argv = append(argv, name)
	argv = append(argv, args...)
	out, err := p.Runner.Run(ctx, p.Prefix[0], argv...)
	if errors.Is(err, ErrNotFound) {
		// The missing program is the prefix's, not the command's; keep
		// ErrNotFound out of the chain so callers do not report the
		// command itself as missing.
		return nil, fmt.Errorf("%s is not installed or not on PATH", p.Prefix[0])
	}
	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		// Name the command that failed, not only the prefix that ran it.
		exitErr.Name = strings.Join(append([]string{p.Prefix[0]}, name), " … ")
	}
	return out, err
}
