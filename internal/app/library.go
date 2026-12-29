package app

import (
	"context"
	"log/slog"
	"reflect"
	"sync"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// SongSource lists the songs that exist now, in a stable order, and deletes
// songs and folders.
type SongSource interface {
	Scan(ctx context.Context) ([]domain.Song, error)
	Delete(paths []string) error
}

// LibraryConfig says when the library is scanned again. A scan starts after
// Changes has been quiet for Quiet. Publish receives each new revision.
type LibraryConfig struct {
	Changes <-chan struct{}
	Quiet   time.Duration
	Publish func(revision int64)
}

// Library keeps the list of songs current.
type Library struct {
	source SongSource
	cfg    LibraryConfig
	log    *slog.Logger

	mu       sync.Mutex
	songs    []domain.Song
	revision int64
	byPath   map[string]domain.Song
	rescan   chan struct{}
}

// NewLibrary returns an empty library. The first revision should differ between
// runs, so a client notices a restart.
func NewLibrary(source SongSource, cfg LibraryConfig, revision int64, log *slog.Logger) *Library {
	if cfg.Quiet <= 0 {
		cfg.Quiet = 3 * time.Second
	}
	return &Library{source: source, cfg: cfg, revision: revision, log: log, rescan: make(chan struct{}, 1)}
}

// Songs returns the songs and their revision. The caller must not change them.
func (l *Library) Songs() ([]domain.Song, int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.songs, l.revision
}

// Has tells whether every path is a song.
func (l *Library) Has(paths []string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, p := range paths {
		if _, ok := l.byPath[p]; !ok {
			return false
		}
	}
	return true
}

// Song returns the song at path.
func (l *Library) Song(path string) (domain.Song, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	s, ok := l.byPath[path]
	return s, ok
}

// Length returns the length of a song, or 0 when it is not known.
func (l *Library) Length(path string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.byPath[path].Length
}

// Delete removes songs and folders, then scans without waiting.
func (l *Library) Delete(paths []string) error {
	err := l.source.Delete(paths)
	select {
	case l.rescan <- struct{}{}:
	default:
	}
	return err
}

// Run scans once, then after each change, until ctx ends.
func (l *Library) Run(ctx context.Context) {
	l.publish()
	l.scan(ctx)
	quiet := time.NewTimer(l.cfg.Quiet)
	quiet.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.cfg.Changes:
			quiet.Reset(l.cfg.Quiet)
		case <-l.rescan:
			l.scan(ctx)
		case <-quiet.C:
			l.scan(ctx)
		}
	}
}

func (l *Library) scan(ctx context.Context) {
	songs, err := l.source.Scan(ctx)
	if err != nil {
		if ctx.Err() == nil {
			l.log.Warn("music folder not scanned", "error", err)
		}
		return
	}
	l.mu.Lock()
	if reflect.DeepEqual(l.songs, songs) {
		l.mu.Unlock()
		return
	}
	l.songs = songs
	l.byPath = make(map[string]domain.Song, len(songs))
	for _, s := range songs {
		l.byPath[s.Path] = s
	}
	l.revision++
	l.mu.Unlock()
	l.publish()
}

func (l *Library) publish() {
	if l.cfg.Publish == nil {
		return
	}
	_, revision := l.Songs()
	l.cfg.Publish(revision)
}
