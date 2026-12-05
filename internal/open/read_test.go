package open

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gsperry/agent-desk/internal/send"
)

func TestRead(t *testing.T) {
	dir := t.TempDir()
	other := t.TempDir()
	write := func(path, text string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	readme := write(filepath.Join(dir, "README.md"), "# Title\n")
	write(filepath.Join(dir, "bin.dat"), "a\x00b")
	write(filepath.Join(dir, "latin1.txt"), "caf\xe9")
	write(filepath.Join(dir, "big.txt"), strings.Repeat("x", MaxView+1))
	secret := write(filepath.Join(other, "secret.txt"), "outside")
	if err := os.Symlink(secret, filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(readme, filepath.Join(dir, "inner.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		req    ReadRequest
		want   string
		reason send.Reason
	}{
		{"relative", ReadRequest{SessionID: "s1", Path: "README.md"}, "# Title\n", ""},
		{"absolute outside, local", ReadRequest{SessionID: "s1", Path: secret}, "outside", ""},
		{"absolute outside, inside only", ReadRequest{SessionID: "s1", Path: secret, Inside: true}, "", reasonOutside},
		{"dot dot, inside only", ReadRequest{SessionID: "s1", Path: "../" + filepath.Base(other) + "/secret.txt", Inside: true}, "", reasonOutside},
		{"symlink out, inside only", ReadRequest{SessionID: "s1", Path: "link.txt", Inside: true}, "", reasonOutside},
		{"symlink in, inside only", ReadRequest{SessionID: "s1", Path: "inner.md", Inside: true}, "# Title\n", ""},
		{"unknown session, inside only", ReadRequest{SessionID: "nope", Path: readme, Inside: true}, "", reasonOutside},
		{"binary", ReadRequest{SessionID: "s1", Path: "bin.dat"}, "", reasonBinary},
		{"not UTF-8", ReadRequest{SessionID: "s1", Path: "latin1.txt"}, "", reasonBinary},
		{"too large", ReadRequest{SessionID: "s1", Path: "big.txt"}, "", reasonTooLarge},
		{"directory", ReadRequest{SessionID: "s1", Path: "docs"}, "", reasonBadRequest},
		{"missing", ReadRequest{SessionID: "s1", Path: "nope.md"}, "", reasonNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := &Opener{Sessions: sessions{dir: dir}}
			f, err := o.Read(tt.req)
			if tt.reason != "" {
				var refused *send.Refused
				if !errors.As(err, &refused) || refused.Reason != tt.reason {
					t.Fatalf("err = %v, want %s", err, tt.reason)
				}
				return
			}
			if err != nil || f.Text != tt.want || f.Version == "" {
				t.Fatalf("got %+v, %v; want text %q", f, err, tt.want)
			}
		})
	}
}

func TestReadUnchanged(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.md")
	if err := os.WriteFile(path, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	o := &Opener{Sessions: sessions{dir: dir}}
	first, err := o.Read(ReadRequest{SessionID: "s1", Path: "a.md"})
	if err != nil {
		t.Fatal(err)
	}
	same, err := o.Read(ReadRequest{SessionID: "s1", Path: "a.md", Known: first.Version})
	if err != nil || !same.Unchanged || same.Text != "" {
		t.Fatalf("same version: %+v, %v", same, err)
	}
	if err := os.WriteFile(path, []byte("one two"), 0o600); err != nil {
		t.Fatal(err)
	}
	changed, err := o.Read(ReadRequest{SessionID: "s1", Path: "a.md", Known: first.Version})
	if err != nil || changed.Unchanged || changed.Text != "one two" {
		t.Fatalf("changed: %+v, %v", changed, err)
	}
}
