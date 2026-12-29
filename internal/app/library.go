package app

import (
	"context"
	"log/slog"
	"reflect"
	"sync"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// SongSource lists the songs that exist now, in a stable order.
type SongSource interface {
	Scan(ctx context.Context) ([]domain.Song, error)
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
}

// NewLibrary returns an empty library. The first revision should differ between
// runs, so a client notices a restart.
func NewLibrary(source SongSource, cfg LibraryConfig, revision int64, log *slog.Logger) *Library {
	if cfg.Quiet <= 0 {
		cfg.Quiet = 3 * time.Second
	}
	return &Library{source: source, cfg: cfg, revision: revision, log: log}
}

// Songs returns the songs and their revision. The caller must not change them.
func (l *Library) Songs() ([]domain.Song, int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.songs, l.revision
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
