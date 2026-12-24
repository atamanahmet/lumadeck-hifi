// Package app runs the player: it connects the domain rules to the audio
// player, the drive and the clients.
package app

import (
	"context"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// AudioEventKind tells what the audio player reported.
type AudioEventKind int

const (
	// AudioStarted means the requested track is playing. Track is set.
	AudioStarted AudioEventKind = iota + 1
	// AudioTrackChanged means the player moved to another track by itself. Track is set.
	AudioTrackChanged
	// AudioPosition carries the time since the start of the disc in Position.
	AudioPosition
	// AudioEnded means the disc played to its end.
	AudioEnded
	// AudioFailed means the player reported a read or playback error.
	AudioFailed
	// AudioDied means the audio player process or its connection is gone.
	AudioDied
)

// AudioEvent is one report from the audio player.
type AudioEvent struct {
	Kind     AudioEventKind
	Track    int
	Position time.Duration
}

// Audio plays tracks of the disc. A deadline on ctx bounds each call.
// A call that hits its deadline returns an error wrapping context.DeadlineExceeded.
type Audio interface {
	PlayTrack(ctx context.Context, track int) error
	Pause(ctx context.Context) error
	Resume(ctx context.Context) error
	Stop(ctx context.Context) error
	SetVolume(ctx context.Context, level int) error
	Events() <-chan AudioEvent
}

// Drive reads the disc and ejects it. Errors wrap domain.ErrNoDisc,
// domain.ErrDriveLost or domain.ErrDriveNotAnswering.
type Drive interface {
	Disc(ctx context.Context) (domain.Disc, error)
	Eject(ctx context.Context) error
}

// VolumeStore keeps the last volume level between runs.
type VolumeStore interface {
	Load() int
	Save(level int) error
}
