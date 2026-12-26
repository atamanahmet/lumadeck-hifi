package sockfile

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveStaleLeavesAFreePathAlone(t *testing.T) {
	if err := RemoveStale(filepath.Join(t.TempDir(), "none")); err != nil {
		t.Errorf("RemoveStale error = %v, want nil", err)
	}
}

func TestRemoveStaleKeepsARegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(path, []byte("keep me"), 0o600)

	err := RemoveStale(path)

	if err == nil {
		t.Error("RemoveStale on a regular file error = nil, want an error")
	}
	if _, statErr := os.Stat(path); statErr != nil {
		t.Errorf("file is gone: %v, want it kept", statErr)
	}
}

func TestRemoveStaleDeletesALeftoverSocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "lm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()

	if err := RemoveStale(path); err != nil {
		t.Fatalf("RemoveStale error = %v, want nil", err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("socket file still there: %v", err)
	}
}
