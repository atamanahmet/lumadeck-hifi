// Package inotify tells when something changes in a set of folders. It uses the
// Linux file events, so nothing polls the disk.
package inotify

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
)

const mask = syscall.IN_CREATE | syscall.IN_CLOSE_WRITE | syscall.IN_DELETE |
	syscall.IN_MOVED_FROM | syscall.IN_MOVED_TO |
	syscall.IN_DELETE_SELF | syscall.IN_MOVE_SELF | syscall.IN_ONLYDIR

// Watcher watches folders, without their subfolders.
type Watcher struct {
	fd   int
	file *os.File
}

// New returns a watcher with no folders.
func New() (*Watcher, error) {
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK)
	if err != nil {
		return nil, fmt.Errorf("inotify: %w", err)
	}
	return &Watcher{fd: fd, file: os.NewFile(uintptr(fd), "inotify")}, nil
}

// Add watches a folder. Adding a watched folder again changes nothing.
func (w *Watcher) Add(dir string) error {
	if _, err := syscall.InotifyAddWatch(w.fd, dir, mask); err != nil {
		return fmt.Errorf("watch %s: %w", dir, err)
	}
	return nil
}

// Run sends on changed after events in the watched folders. A send is dropped
// when one is already waiting. It closes the watcher when ctx ends.
func (w *Watcher) Run(ctx context.Context, changed chan<- struct{}) error {
	defer context.AfterFunc(ctx, func() { w.file.Close() })()
	buf := make([]byte, 4096)
	for {
		if _, err := w.file.Read(buf); err != nil {
			if ctx.Err() != nil || errors.Is(err, os.ErrClosed) {
				return nil
			}
			return fmt.Errorf("inotify: %w", err)
		}
		select {
		case changed <- struct{}{}:
		default:
		}
	}
}
