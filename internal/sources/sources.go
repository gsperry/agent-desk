// Package sources is the list of agent-managers Agent Desk shows: the local
// one, and others reached through a command prefix such as
// docker exec -i <container>. It loads sources.json and namespaces session
// ids so two sources never collide.
package sources

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// Local is the source of sessions on this Mac. It is always present and is
// not listed in sources.json.
const Local = "local"

// Source is an agent-manager reached through Prefix, whose Claude Code
// transcripts are on this Mac under Projects.
type Source struct {
	Name string `json:"name"`
	// Prefix runs before every agent-manager and tmux command, as separate
	// arguments: ["docker", "exec", "-i", "<container>"].
	Prefix []string `json:"prefix"`
	// Projects holds the source's <project>/<conversation id>.jsonl
	// transcripts, a folder on this Mac.
	Projects string `json:"projects"`
}

// Config is sources.json.
type Config struct {
	// PasteDir is where pasted images are saved. Empty is the default
	// cache folder.
	PasteDir string   `json:"pasteDir,omitempty"`
	Sources  []Source `json:"sources"`
}

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// maxPrefix bounds the prefix's length and each argument's.
const (
	maxPrefix    = 16
	maxPrefixArg = 256
)

// ErrNotOwnerOnly is a sources.json other accounts can read or change. It
// names commands Agent Desk runs, so only its owner may.
var ErrNotOwnerOnly = errors.New("sources.json must be readable and writable only by you")

// Load reads and checks path. A missing file is an empty Config: only the
// local source.
func Load(path string) (Config, error) {
	c, err := read(path)
	if err != nil {
		return Config{}, err
	}
	return c, c.Validate()
}

// read reads path without checking its contents.
func read(path string) (Config, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}
	if !info.Mode().IsRegular() {
		return Config{}, fmt.Errorf("%s is not a regular file", path)
	}
	if info.Mode().Perm()&0o077 != 0 || !ownedByMe(info) {
		return Config{}, fmt.Errorf("%w: chmod 600 %s", ErrNotOwnerOnly, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var c Config
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("sources.json: %w", err)
	}
	return c, nil
}

// Validate checks names, prefixes and folders.
func (c Config) Validate() error {
	if c.PasteDir != "" && !filepath.IsAbs(c.PasteDir) {
		return fmt.Errorf("sources.json: pasteDir must be an absolute path")
	}
	seen := map[string]bool{}
	for i, s := range c.Sources {
		switch {
		case !validName.MatchString(s.Name):
			return fmt.Errorf("sources.json: source %d: name %q must be lowercase letters, digits and dashes, at most 32", i+1, s.Name)
		case s.Name == Local:
			return fmt.Errorf("sources.json: %q is the built-in source and cannot be listed", Local)
		case seen[s.Name]:
			return fmt.Errorf("sources.json: two sources are named %q", s.Name)
		case len(s.Prefix) == 0 || len(s.Prefix) > maxPrefix:
			return fmt.Errorf("sources.json: source %q needs a prefix of 1 to %d arguments", s.Name, maxPrefix)
		case !filepath.IsAbs(s.Projects):
			return fmt.Errorf("sources.json: source %q needs projects, an absolute folder on this Mac", s.Name)
		}
		for _, a := range s.Prefix {
			if a == "" || len(a) > maxPrefixArg || strings.ContainsFunc(a, unicode.IsControl) {
				return fmt.Errorf("sources.json: source %q has an empty, long or control-character prefix argument", s.Name)
			}
		}
		seen[s.Name] = true
	}
	return nil
}

// Join is the id Agent Desk uses for a session: the bare id for the local
// source, <source>.<id> for others.
func Join(source, id string) string {
	if source == "" || source == Local {
		return id
	}
	return source + "." + id
}

// Split undoes Join. An id without a dot is local.
func Split(id string) (source, raw string) {
	if s, r, ok := strings.Cut(id, "."); ok {
		return s, r
	}
	return Local, id
}

// Name is a session's source as the state shows it: "" for local.
func Name(source string) string {
	if source == Local {
		return ""
	}
	return source
}
