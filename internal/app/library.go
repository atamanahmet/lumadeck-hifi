package app

import (
	"context"
	"log/slog"
	"path"
	"reflect"
	"sync"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// SongSource lists the songs that exist now, in a stable order, and lists,
// renames and deletes the files around them.
type SongSource interface {
	Scan(ctx context.Context) ([]domain.Song, error)
	Delete(paths []string) error
	CanRename(from, to string) error
	Rename(from, to string) error
	Files(folder string) ([]domain.FileEntry, error)
	Mkdir(path string) error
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
	l.scanSoon()
	return err
}

// Rename renames a file or folder, then scans without waiting. The songs are
// found under their new paths at once.
func (l *Library) Rename(from, to string) error {
	if err := l.source.Rename(from, to); err != nil {
		return err
	}
	l.mu.Lock()
	var moved []domain.Song
	for path, song := range l.byPath {
		if song.Path = domain.Renamed(path, from, to); song.Path != path {
			moved = append(moved, song)
		}
	}
	for _, song := range moved {
		l.byPath[song.Path] = song
	}
	l.mu.Unlock()
	l.scanSoon()
	return nil
}

// Files lists one folder of the music folder.
func (l *Library) Files(folder string) ([]domain.FileEntry, error) {
	return l.source.Files(folder)
}

// Mkdir makes a folder.
func (l *Library) Mkdir(path string) error {
	return l.source.Mkdir(path)
}

// Move moves files and folders into the folder to, "" is the music folder.
// Nothing moves unless every one can. It returns what moved, old path to new.
func (l *Library) Move(paths []string, to string) ([][2]string, error) {
	var moves [][2]string
	taken := map[string]bool{}
	for _, from := range paths {
		next := path.Join(to, path.Base(from))
		if err := l.source.CanRename(from, next); err != nil {
			return nil, err
		}
		if taken[next] {
			return nil, domain.ErrNameTaken
		}
		taken[next] = true
		moves = append(moves, [2]string{from, next})
	}
	for i, move := range moves {
		if err := l.Rename(move[0], move[1]); err != nil {
			return moves[:i], err
		}
	}
	return moves, nil
}

func (l *Library) scanSoon() {
	select {
	case l.rescan <- struct{}{}:
	default:
	}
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
