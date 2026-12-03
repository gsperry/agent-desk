package manage

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// maxSubdirs bounds the folders one listing returns.
const maxSubdirs = 500

// home is the folder ~/ stands for: Home when set, as in fixture mode,
// else the user's home.
func (m *Manager) home() (string, error) {
	if m.Home != "" {
		return m.Home, nil
	}
	return os.UserHomeDir()
}

// Subdirs lists the folders in dir, for the new session form to offer as
// the path is typed. dir is ~/ or a path under the home folder, written
// with ~/ or in full; anything outside home is refused, symlinks included.
// Only names of folders come back: no files, and no hidden folders.
func (m *Manager) Subdirs(dir string) ([]string, error) {
	home, err := m.home()
	if err != nil {
		return nil, err
	}
	dir = strings.TrimSpace(dir)
	switch {
	case dir == "~" || dir == "~/":
		dir = home
	case strings.HasPrefix(dir, "~/"):
		dir = filepath.Join(home, dir[2:])
	case !filepath.IsAbs(dir):
		return nil, refuse("List folders under ~/ or a full path in your home folder.")
	}
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(filepath.Clean(dir))
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	if real != realHome && !strings.HasPrefix(real, realHome+string(filepath.Separator)) {
		return nil, refuse("Agent Desk lists folders only inside your home folder.")
	}
	entries, err := os.ReadDir(real)
	if err != nil {
		return []string{}, nil
	}
	names := []string{}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		isDir := e.IsDir()
		if !isDir && e.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(filepath.Join(real, name)); err == nil {
				isDir = info.IsDir()
			}
		}
		if isDir {
			names = append(names, name)
		}
	}
	sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
	if len(names) > maxSubdirs {
		names = names[:maxSubdirs]
	}
	return names, nil
}
