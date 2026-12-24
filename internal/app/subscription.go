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

	AllTopics = TopicState | TopicPosition | TopicDisc
)

// Position is a position event.
type Position struct {
	Track    int
	Position time.Duration
}

// Update holds what a subscriber has not received yet. Only the newest value of
// each kind is kept, so a slow subscriber costs a fixed amount of memory.
type Update struct {
	State       *domain.State
	Position    *Position
	DiscChanged bool
	Disc        *domain.Disc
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

func (s *Subscription) putState(st domain.State) {
	s.mu.Lock()
	if s.topics&TopicState != 0 {
		s.pending.State = &st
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

func (s *Subscription) setTopics(t Topics, st domain.State, d *domain.Disc) {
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
	if s.pending.State != nil || s.pending.DiscChanged {
		s.signal()
	}
	s.mu.Unlock()
}
