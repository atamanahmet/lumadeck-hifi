package app

import (
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

const (
	maxPlaylist = 500
	// maxPlaylistBytes keeps the list, as JSON, inside one protocol line.
	maxPlaylistBytes = 200 << 10
)

// PathStore keeps a list of paths.
type PathStore interface {
	Load() ([]string, error)
	Save(paths []string) error
}

// Playlist is the one list of preferred songs. It is read from its store each
// time, so a file edited by hand counts.
type Playlist struct {
	store   PathStore
	publish func(revision int64)
	log     *slog.Logger

	mu       sync.Mutex
	revision int64
}

// NewPlaylist returns the playlist and publishes its first revision.
func NewPlaylist(store PathStore, revision int64, publish func(int64), log *slog.Logger) *Playlist {
	publish(revision)
	return &Playlist{store: store, publish: publish, revision: revision, log: log}
}

// Paths returns the songs of the list.
func (p *Playlist) Paths() ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.store.Load()
}

// Add puts paths at the end and skips those already there. It adds all or none.
// The caller checks that the songs exist.
func (p *Playlist) Add(paths []string) ([]string, error) {
	return p.change(func(list []string) ([]string, error) {
		have := make(map[string]bool, len(list))
		for _, path := range list {
			have[path] = true
		}
		for _, path := range paths {
			if strings.ContainsAny(path, "\r\n") {
				return nil, domain.ErrNoSuchFile
			}
			if !have[path] {
				list = append(list, path)
				have[path] = true
			}
		}
		b, err := json.Marshal(list)
		if err != nil {
			return nil, err
		}
		if len(list) > maxPlaylist || len(b) > maxPlaylistBytes {
			return nil, domain.ErrPlaylistFull
		}
		return list, nil
	})
}

// Remove takes paths out of the list.
func (p *Playlist) Remove(paths []string) ([]string, error) {
	return p.change(func(list []string) ([]string, error) {
		return slices.DeleteFunc(list, func(path string) bool { return slices.Contains(paths, path) }), nil
	})
}

// Forget takes deleted songs and folders out of the list.
func (p *Playlist) Forget(removed []string) {
	_, err := p.change(func(list []string) ([]string, error) {
		return slices.DeleteFunc(list, func(path string) bool { return domain.Covers(removed, path) }), nil
	})
	if err != nil {
		p.log.Warn("deleted songs stay in the playlist", "error", err)
	}
}

// Rename gives the songs of a renamed folder their new paths.
func (p *Playlist) Rename(from, to string) {
	_, err := p.change(func(list []string) ([]string, error) {
		for i, path := range list {
			list[i] = domain.Renamed(path, from, to)
		}
		return list, nil
	})
	if err != nil {
		p.log.Warn("renamed songs keep the old path in the playlist", "error", err)
	}
}

// change applies edit to the list and saves it when it differs.
func (p *Playlist) change(edit func([]string) ([]string, error)) ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	list, err := p.store.Load()
	if err != nil {
		return nil, err
	}
	next, err := edit(slices.Clone(list))
	if err != nil {
		return nil, err
	}
	if slices.Equal(list, next) {
		return next, nil
	}
	if err := p.store.Save(next); err != nil {
		return nil, err
	}
	p.revision++
	p.publish(p.revision)
	return next, nil
}
