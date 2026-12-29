//go:build !linux

package inotify

import (
	"context"
	"errors"
)

// Watcher does nothing outside Linux.
type Watcher struct{}

// New reports that folders cannot be watched on this system.
func New() (*Watcher, error) {
	return nil, errors.New("folder watching needs linux")
}

// Add does nothing.
func (w *Watcher) Add(string) error { return nil }

// Run waits for ctx to end.
func (w *Watcher) Run(ctx context.Context, _ chan<- struct{}) error {
	<-ctx.Done()
	return nil
}
