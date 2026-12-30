// Package open opens a file from a transcript in VS Code, or an HTML page
// in the browser, or reads a file for the viewer.
package open

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode"

	"github.com/gsperry/agent-desk/internal/hub"
	"github.com/gsperry/agent-desk/internal/run"
	"github.com/gsperry/agent-desk/internal/send"
)

type Sessions interface {
	State() hub.State
}

type Request struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Line      int    `json:"line"`
	// App is what opens the file: "" for VS Code, or AppBrowser.
	App string `json:"app"`
}

// AppBrowser opens an HTML page in the default browser.
const AppBrowser = "browser"

const (
	reasonNotFound   send.Reason = "not_found"
	reasonNoEditor   send.Reason = "no_editor"
	reasonBadRequest send.Reason = "bad_request"
	// reasonOtherSource refuses a file named by a session in another
	// source, whose folders are not on this Mac.
	reasonOtherSource send.Reason = "other_source"
)

// macOSCode is where VS Code keeps its CLI when "Install 'code' command in
// PATH" was never run.
const macOSCode = "/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code"

type Opener struct {
	Sessions Sessions
	Runner   run.Runner
	// Editor is the command to run; empty finds VS Code's code.
	Editor string
	// Browser is the command that hands a file to the default browser;
	// empty is the system's.
	Browser string
}

// Open runs `code -g path[:line]` for a path that exists. A relative path
// resolves against the session's working directory. With AppBrowser it
// opens an HTML page in the browser instead.
func (o *Opener) Open(ctx context.Context, req Request) error {
	if req.App != "" && req.App != AppBrowser {
		return &send.Refused{Reason: reasonBadRequest, Message: "Files open in VS Code or the browser only."}
	}
	path, err := o.resolve(req)
	if err != nil {
		return err
	}
	if req.App == AppBrowser {
		return o.browse(ctx, path)
	}
	editor := o.Editor
	if editor == "" {
		if editor, err = findCode(); err != nil {
			return err
		}
	}
	target := path
	if req.Line > 0 {
		target += ":" + strconv.Itoa(req.Line)
	}
	_, err = o.Runner.Run(ctx, editor, "-g", target)
	return err
}

// browse hands a page to the system's opener, which would run or launch
// other kinds of file, so only a regular file whose real name, with
// symlinks resolved, is HTML is passed on.
func (o *Opener) browse(ctx context.Context, path string) error {
	refused := &send.Refused{Reason: reasonBadRequest, Message: "Only HTML files open in the browser from here."}
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return refused
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".html", ".htm":
	default:
		return refused
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return refused
	}
	browser := o.Browser
	if browser == "" {
		browser = "xdg-open"
		if runtime.GOOS == "darwin" {
			browser = "/usr/bin/open"
		}
	}
	_, err = o.Runner.Run(ctx, browser, path)
	return err
}

func (o *Opener) resolve(req Request) (string, error) {
	p := strings.TrimSpace(strings.TrimPrefix(req.Path, "file://"))
	if p == "" || req.Line < 0 || strings.ContainsFunc(p, unicode.IsControl) {
		return "", &send.Refused{Reason: reasonBadRequest, Message: "No file path to open."}
	}
	for _, s := range o.Sessions.State().Sessions {
		if s.ID == req.SessionID && s.Source != "" {
			return "", &send.Refused{Reason: reasonOtherSource, Message: fmt.Sprintf("This session runs in %s; its files are not on this Mac.", s.Source)}
		}
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[2:])
		}
	}
	if !filepath.IsAbs(p) {
		dir := o.sessionDir(req.SessionID)
		if dir == "" {
			return "", &send.Refused{Reason: reasonNotFound, Message: fmt.Sprintf("Cannot resolve %s without the session's directory.", p)}
		}
		p = filepath.Join(dir, p)
	}
	p = filepath.Clean(p)
	info, err := os.Stat(p)
	if err != nil {
		return "", &send.Refused{Reason: reasonNotFound, Message: fmt.Sprintf("%s does not exist.", p)}
	}
	// A directory would open as a VS Code workspace, a bigger step than
	// viewing a file a transcript mentions.
	if info.IsDir() {
		return "", &send.Refused{Reason: reasonBadRequest, Message: fmt.Sprintf("%s is a directory; only files open from here.", p)}
	}
	return p, nil
}

func (o *Opener) sessionDir(id string) string {
	for _, s := range o.Sessions.State().Sessions {
		if s.ID == id {
			return s.Directory
		}
	}
	return ""
}

func findCode() (string, error) {
	if p, err := exec.LookPath("code"); err == nil {
		return p, nil
	}
	if runtime.GOOS == "darwin" {
		if _, err := os.Stat(macOSCode); err == nil {
			return macOSCode, nil
		}
	}
	return "", &send.Refused{Reason: reasonNoEditor, Message: "VS Code's code command was not found. In VS Code, run \"Shell Command: Install 'code' command in PATH\"."}
}

// LogRunner records commands in a file instead of running them, for
// fixture mode.
type LogRunner struct {
	Path string
}

func (l LogRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f, err := os.OpenFile(l.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	_, err = fmt.Fprintln(f, strings.Join(append([]string{filepath.Base(name)}, args...), " "))
	return nil, err
}
