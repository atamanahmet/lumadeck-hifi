package app

import (
	"sync"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// Topics is a set of event topics.
type Topics uint8

const (
	TopicState Topics = 1 << iota
	TopicPosition
	TopicDisc
	TopicLibrary

	AllTopics = TopicState | TopicPosition | TopicDisc | TopicLibrary
)

// Position is a position event.
type Position struct {
	Track    int
	Path     string
	Position time.Duration
}

// LibraryInfo is a library event. Played is the song counted last, or nil.
type LibraryInfo struct {
	Revision         int64
	PlaylistRevision int64
	Played           *Played
}

// Played is a song and how often it was played.
type Played struct {
	Path  string
	Plays int
}

// Update holds what a subscriber has not received yet. Only the newest value of
// each kind is kept, so a slow subscriber costs a fixed amount of memory.
type Update struct {
	State       *domain.State
	Position    *Position
	DiscChanged bool
	Disc        *domain.Disc
	Library     *LibraryInfo
}

// Subscription collects updates for one client.
type Subscription struct {
	mu      sync.Mutex
	topics  Topics
	pending Update
	ready   chan struct{}
}

func newSubscription() *Subscription {
	return &Subscription{ready: make(chan struct{}, 1)}
}

// Ready receives a value when Take has something to return.
func (s *Subscription) Ready() <-chan struct{} {
	return s.ready
}

// Take returns the pending updates and clears them.
func (s *Subscription) Take() Update {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.pending
	s.pending = Update{}
	return u
}

func (s *Subscription) signal() {
	select {
	case s.ready <- struct{}{}:
	default:
	}
}

// putState drops a position not sent yet, it may belong to the previous song and
// the state has its own.
func (s *Subscription) putState(st domain.State) {
	s.mu.Lock()
	if s.topics&TopicState != 0 {
		s.pending.State = &st
		s.pending.Position = nil
		s.signal()
	}
	s.mu.Unlock()
}

func (s *Subscription) putPosition(p Position) {
	s.mu.Lock()
	if s.topics&TopicPosition != 0 {
		s.pending.Position = &p
		s.signal()
	}
	s.mu.Unlock()
}

func (s *Subscription) putDisc(d *domain.Disc) {
	s.mu.Lock()
	if s.topics&TopicDisc != 0 {
		s.pending.DiscChanged = true
		s.pending.Disc = d
		s.signal()
	}
	s.mu.Unlock()
}

func (s *Subscription) putLibrary(info LibraryInfo) {
	s.mu.Lock()
	if s.topics&TopicLibrary != 0 {
		s.pending.Library = &info
		s.signal()
	}
	s.mu.Unlock()
}

func (s *Subscription) setTopics(t Topics, st domain.State, d *domain.Disc, library LibraryInfo) {
	s.mu.Lock()
	s.topics = t
	s.pending = Update{}
	if t&TopicState != 0 {
		s.pending.State = &st
	}
	if t&TopicDisc != 0 {
		s.pending.DiscChanged = true
		s.pending.Disc = d
	}
	if t&TopicLibrary != 0 {
		s.pending.Library = &library
	}
	if s.pending.State != nil || s.pending.DiscChanged || s.pending.Library != nil {
		s.signal()
	}
	s.mu.Unlock()
}
