package app

import (
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"
)

type diskStore struct {
	writes chan [2]int
	fail   error
}

func (s *diskStore) Load() (int, int) { return 10, 100 }

func (s *diskStore) Save(level, highest int) error {
	s.writes <- [2]int{level, highest}
	return s.fail
}

func newDelayed(s *diskStore, delay time.Duration) *DelayedVolume {
	d := NewDelayedVolume(s, delay, slog.New(slog.NewTextHandler(io.Discard, nil)))
	d.Load()
	return d
}

func written(s *diskStore) [][2]int {
	var all [][2]int
	for len(s.writes) > 0 {
		all = append(all, <-s.writes)
	}
	return all
}

func TestDelayedVolumeWritesOnlyTheLastLevel(t *testing.T) {
	s := &diskStore{writes: make(chan [2]int, 40)}
	d := newDelayed(s, time.Hour)
	for level := 11; level <= 30; level++ {
		d.Save(level, 100)
	}
	if got := written(s); got != nil {
		t.Fatalf("writes before the delay = %v, want none", got)
	}

	d.Flush()
	d.Flush()

	if got := written(s); !slices.Equal(got, [][2]int{{30, 100}}) {
		t.Errorf("writes = %v, want one of level 30", got)
	}
}

func TestDelayedVolumeWritesByItselfAfterTheDelay(t *testing.T) {
	s := &diskStore{writes: make(chan [2]int, 1)}

	newDelayed(s, time.Millisecond).Save(30, 100)

	select {
	case got := <-s.writes:
		if got != [2]int{30, 100} {
			t.Errorf("write = %v, want level 30", got)
		}
	case <-time.After(5 * time.Second):
		t.Error("no write after the delay")
	}
}

func TestDelayedVolumeWritesANewHighestLevelAtOnce(t *testing.T) {
	s := &diskStore{writes: make(chan [2]int, 4), fail: errors.New("full")}
	d := newDelayed(s, time.Hour)

	err := d.Save(10, 50)

	if got := written(s); err == nil || !slices.Equal(got, [][2]int{{10, 50}}) {
		t.Errorf("Save = %v, writes %v, want the error and one write", err, got)
	}
}

type slowStore struct {
	started, release chan int
}

func (s *slowStore) Load() (int, int) { return 10, 100 }

func (s *slowStore) Save(level, _ int) error {
	s.started <- level
	<-s.release
	return nil
}

func TestDelayedVolumeSaveDoesNotWaitForASlowWrite(t *testing.T) {
	s := &slowStore{started: make(chan int, 2), release: make(chan int)}
	d := NewDelayedVolume(s, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
	d.Load()
	d.Save(20, 100)
	done := make(chan error)
	go func() { done <- d.Flush() }()
	first := <-s.started

	d.Save(21, 100)

	s.release <- 0
	<-done
	go func() { done <- d.Flush() }()
	second := <-s.started
	s.release <- 0
	<-done
	if first != 20 || second != 21 {
		t.Errorf("writes = %d then %d, want 20 then 21", first, second)
	}
}
