package open

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gsperry/agent-desk/internal/send"
)

// MaxView is the largest file the viewer shows.
const MaxView = 1 << 20

const (
	reasonTooLarge send.Reason = "too_large"
	reasonBinary   send.Reason = "binary"
	reasonOutside  send.Reason = "outside"
)

// File is a text file for the viewer.
type File struct {
	Path string `json:"path"`
	// Version changes when the file does: its size and modification time.
	Version   string `json:"version"`
	Text      string `json:"text,omitempty"`
	Unchanged bool   `json:"unchanged,omitempty"`
}

// ReadRequest asks for a file's text. Known is the version the caller
// already holds; a match returns Unchanged without the text.
type ReadRequest struct {
	SessionID string
	Path      string
	Known     string
	// Inside limits the file to the session's directory, symlinks
	// resolved. Remote callers always set it.
	Inside bool
}

// Read returns a text file's contents, refusing directories, binary files
// and files over MaxView.
func (o *Opener) Read(req ReadRequest) (*File, error) {
	path, err := o.resolve(Request{SessionID: req.SessionID, Path: req.Path})
	if err != nil {
		return nil, err
	}
	if req.Inside {
		if path, err = o.inside(req.SessionID, path); err != nil {
			return nil, err
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, &send.Refused{Reason: reasonNotFound, Message: fmt.Sprintf("%s cannot be read.", path)}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, &send.Refused{Reason: reasonBadRequest, Message: fmt.Sprintf("%s is not a regular file.", path)}
	}
	version := strconv.FormatInt(info.Size(), 10) + "-" + strconv.FormatInt(info.ModTime().UnixNano(), 10)
	if req.Known != "" && req.Known == version {
		return &File{Path: path, Version: version, Unchanged: true}, nil
	}
	if info.Size() > MaxView {
		return nil, &send.Refused{Reason: reasonTooLarge, Message: fmt.Sprintf("%s is over 1 MB, too large to show here.", path)}
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxView+1))
	if err != nil {
		return nil, &send.Refused{Reason: reasonNotFound, Message: fmt.Sprintf("%s cannot be read.", path)}
	}
	if len(data) > MaxView {
		return nil, &send.Refused{Reason: reasonTooLarge, Message: fmt.Sprintf("%s is over 1 MB, too large to show here.", path)}
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return nil, &send.Refused{Reason: reasonBinary, Message: fmt.Sprintf("%s is not a text file.", path)}
	}
	return &File{Path: path, Version: version, Text: string(data)}, nil
}

// inside returns path with symlinks resolved when it lies within the
// session's directory, and refuses it otherwise.
func (o *Opener) inside(sessionID, path string) (string, error) {
	outside := &send.Refused{Reason: reasonOutside, Message: "Only files inside the session's folder can be viewed from here."}
	dir := o.sessionDir(sessionID)
	if dir == "" {
		return "", outside
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", outside
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", outside
	}
	rel, err := filepath.Rel(root, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", outside
	}
	return real, nil
}
