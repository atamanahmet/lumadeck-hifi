package app

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// RangeAudio applies a volume range to what plays.
type RangeAudio interface {
	SetRange(ctx context.Context, r domain.VolumeRange) error
}

// RangeStore keeps the volume range between runs.
type RangeStore interface {
	Load() domain.VolumeRange
	Save(r domain.VolumeRange) error
}

// Loudness sets how loud the lowest and the highest volume level are.
type Loudness struct {
	audio RangeAudio
	store RangeStore
	log   *slog.Logger

	mu  sync.Mutex
	now domain.VolumeRange
}

// NewLoudness returns the service with the saved range.
func NewLoudness(audio RangeAudio, store RangeStore, log *slog.Logger) *Loudness {
	return &Loudness{audio: audio, store: store, log: log, now: store.Load()}
}

// Range returns the range in use.
func (l *Loudness) Range() domain.VolumeRange {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.now
}

// SetRange applies and saves the range. A failed save is only logged.
func (l *Loudness) SetRange(ctx context.Context, r domain.VolumeRange) error {
	if err := r.Validate(); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.audio.SetRange(ctx, r); err != nil {
		return fmt.Errorf("%w: %v", domain.ErrPlayerUnavailable, err)
	}
	l.now = r
	if err := l.store.Save(r); err != nil {
		l.log.Warn("volume range not saved", "error", err)
	}
	return nil
}
