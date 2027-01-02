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
	// AudioStarted means the requested track or file is playing. Track or Path is set.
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
	// AudioLength carries how long the file is. Path and Length are set.
	AudioLength
)

// AudioEvent is one report from the audio player.
type AudioEvent struct {
	Kind     AudioEventKind
	Track    int
	Position time.Duration
	Length   time.Duration
	// Path is set when the report is about a file.
	Path string
}

// Audio plays tracks of the disc and music files. A deadline on ctx bounds each call.
// A call that hits its deadline returns an error wrapping context.DeadlineExceeded.
type Audio interface {
	PlayTrack(ctx context.Context, track int) error
	PlayFile(ctx context.Context, path string) error
	Pause(ctx context.Context) error
	Resume(ctx context.Context) error
	Stop(ctx context.Context) error
	// Renamed gives the file that plays its new path, for later events.
	Renamed(path string)
	Seek(ctx context.Context, pos time.Duration) error
	SetVolume(ctx context.Context, level int) error
	Events() <-chan AudioEvent
}

// Drive reads the disc and ejects it. Errors wrap domain.ErrNoDisc,
// domain.ErrDriveLost or domain.ErrDriveNotAnswering.
type Drive interface {
	Disc(ctx context.Context) (domain.Disc, error)
	Eject(ctx context.Context) error
}

// VolumeStore keeps the last volume level and the highest allowed one between
// runs.
type VolumeStore interface {
	Load() (level, highest int)
	Save(level, highest int) error
}

// PlayCounter knows song lengths and counts plays.
type PlayCounter interface {
	Length(path string) time.Duration
	Count(path string)
}

// MetaSource finds the names and the cover of a disc on the network.
// Lookup returns no releases when nothing matches. Cover returns
// domain.ErrNoCover when the release has no usable cover.
type MetaSource interface {
	Lookup(ctx context.Context, d domain.Disc) ([]domain.Release, error)
	Cover(ctx context.Context, release string) ([]byte, error)
}

// MetaCache keeps lookup results on disk by disc id, and covers by release id.
// SaveCover with no data records that the release has no cover.
type MetaCache interface {
	Load(discID string) (releases []domain.Release, selected string, ok bool)
	Save(discID string, releases []domain.Release, selected string) error
	LoadCover(release string) ([]byte, bool)
	SaveCover(release string, data []byte) error
}
