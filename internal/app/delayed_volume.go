package app

import (
	"log/slog"
	"sync"
	"time"
)

// DelayedVolume is a VolumeStore that writes a new level only after the level
// rested, so a volume change never waits for the disk. A new highest level is
// written at once.
type DelayedVolume struct {
	store VolumeStore
	delay time.Duration
	log   *slog.Logger

	// writeMu keeps writes in order. It is taken before mu.
	writeMu sync.Mutex
	mu      sync.Mutex
	timer   *time.Timer
	level   int
	highest int
	dirty   bool
}

// NewDelayedVolume returns a DelayedVolume that writes to store.
func NewDelayedVolume(store VolumeStore, delay time.Duration, log *slog.Logger) *DelayedVolume {
	return &DelayedVolume{store: store, delay: delay, log: log}
}

// Load returns the values of the wrapped store.
func (d *DelayedVolume) Load() (int, int) {
	level, highest := d.store.Load()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.level, d.highest = level, highest
	return level, highest
}

// Save keeps the values and restarts the delay. An error is returned only when
// the write happens at once.
func (d *DelayedVolume) Save(level, highest int) error {
	d.mu.Lock()
	now := highest != d.highest
	d.level, d.highest, d.dirty = level, highest, true
	if !now {
		d.restartLocked()
	}
	d.mu.Unlock()
	if now {
		return d.Flush()
	}
	return nil
}

// Flush writes the values that are not written yet.
func (d *DelayedVolume) Flush() error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	d.mu.Lock()
	level, highest, dirty := d.level, d.highest, d.dirty
	d.dirty = false
	if d.timer != nil {
		d.timer.Stop()
	}
	d.mu.Unlock()
	if !dirty {
		return nil
	}
	err := d.store.Save(level, highest)
	if err != nil {
		d.mu.Lock()
		d.dirty = true
		d.mu.Unlock()
	}
	return err
}

func (d *DelayedVolume) restartLocked() {
	if d.timer == nil {
		d.timer = time.AfterFunc(d.delay, d.flushLater)
		return
	}
	d.timer.Reset(d.delay)
}

func (d *DelayedVolume) flushLater() {
	if err := d.Flush(); err != nil {
		d.log.Warn("volume not saved", "error", err)
	}
}
