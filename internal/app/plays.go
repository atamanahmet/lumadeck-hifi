package app

import (
	"log/slog"
	"maps"
	"sync"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// CountStore keeps play counts by song path.
type CountStore interface {
	Load() (map[string]int, error)
	Save(counts map[string]int) error
}

// Plays counts how often each song was played.
type Plays struct {
	store   CountStore
	publish func(path string, plays int)
	log     *slog.Logger

	mu     sync.Mutex
	counts map[string]int
	// readOnly is set when the saved counts could not be read.
	readOnly bool
}

// NewPlays loads the counts. When that fails it counts in memory only, so the
// saved file is not written over.
func NewPlays(store CountStore, publish func(string, int), log *slog.Logger) *Plays {
	p := &Plays{store: store, publish: publish, log: log}
	counts, err := store.Load()
	if err != nil {
		log.Warn("play counts not read, new counts are not saved", "error", err)
		counts, p.readOnly = map[string]int{}, true
	}
	p.counts = counts
	return p
}

// Of returns how often a song was played.
func (p *Plays) Of(path string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.counts[path]
}

// Count adds one play of a song.
func (p *Plays) Count(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.counts[path]++
	p.save()
	p.publish(path, p.counts[path])
}

// Forget drops the counts of deleted songs and folders.
func (p *Plays) Forget(removed []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	before := len(p.counts)
	maps.DeleteFunc(p.counts, func(path string, _ int) bool { return domain.Covers(removed, path) })
	if len(p.counts) != before {
		p.save()
	}
}

// Rename keeps the counts of the songs of a renamed folder.
func (p *Plays) Rename(from, to string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	moved := map[string]int{}
	for path, n := range p.counts {
		if next := domain.Renamed(path, from, to); next != path {
			moved[next] = n
			delete(p.counts, path)
		}
	}
	if len(moved) == 0 {
		return
	}
	maps.Copy(p.counts, moved)
	p.save()
}

func (p *Plays) save() {
	if p.readOnly {
		return
	}
	if err := p.store.Save(p.counts); err != nil {
		p.log.Warn("play counts not saved", "error", err)
	}
}
