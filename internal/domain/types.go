// Package domain holds the player rules. It does no I/O.
package domain

import (
	"errors"
	"time"
)

// MaxVolume is the highest volume level. There is no boost.
const MaxVolume = 100

// Status is what the player is doing.
type Status int

const (
	StatusStopped Status = iota + 1
	StatusLoading
	StatusPlaying
	StatusPaused
)

func (s Status) String() string {
	switch s {
	case StatusStopped:
		return "stopped"
	case StatusLoading:
		return "loading"
	case StatusPlaying:
		return "playing"
	case StatusPaused:
		return "paused"
	}
	return "unknown"
}

// DriveState is what we know about the drive.
type DriveState int

const (
	DriveReady DriveState = iota + 1
	DriveNoDisc
	DriveReading
	DriveLost
	DriveNotAnswering
)

func (d DriveState) String() string {
	switch d {
	case DriveReady:
		return "ready"
	case DriveNoDisc:
		return "no_disc"
	case DriveReading:
		return "reading"
	case DriveLost:
		return "lost"
	case DriveNotAnswering:
		return "not_answering"
	}
	return "unknown"
}

// Track is one audio track. Number starts at 1. Length comes from the disc TOC.
// Start and Sectors are the begin sector and the size in sectors from the same table.
type Track struct {
	Number  int
	Length  time.Duration
	Start   int64
	Sectors int64
}

// Disc is the audio disc in the drive. Meta is filled by the service.
type Disc struct {
	ID     string
	Tracks []Track
	Meta   Metadata
}

// State is a copy of what a client may see.
type State struct {
	Status   Status
	Track    int
	Position time.Duration
	Volume   int
	// VolumeMax is the highest volume level that may be set.
	VolumeMax int
	Shuffle   bool
	Drive     DriveState
	DiscID    string
	Err       error
	// Path is the file that plays. It is empty when the source is the disc.
	Path string
	// Length is how long that file is, as the audio player reads it. Zero is
	// not known.
	Length time.Duration
}

var (
	ErrNoDisc            = errors.New("no disc in the drive")
	ErrInvalidVolumeMax  = errors.New("the highest volume must be 1 to 100")
	ErrNoSuchTrack       = errors.New("no such track")
	ErrBusy              = errors.New("busy, try again after the state changes")
	ErrDriveLost         = errors.New("drive lost")
	ErrDriveNotAnswering = errors.New("drive not answering")
	ErrPlayerUnavailable = errors.New("player unavailable")
	ErrInvalidVolume     = errors.New("volume must be 0 to 100")
	ErrNoCover           = errors.New("no cover for this disc")
	ErrNoRelease         = errors.New("no such release to choose")
	ErrNoSuchFile        = errors.New("no such file")
	ErrNameTaken         = errors.New("that name is taken")
	ErrPlaylistFull      = errors.New("the playlist is full")
	ErrNotSeekable       = errors.New("only a playing or paused file can seek")
)

// ActionKind says what the caller must do after a command or an event.
// The zero value means nothing to do.
type ActionKind int

const (
	ActionNone ActionKind = iota
	ActionPlayTrack
	ActionPause
	ActionResume
	ActionStop
	ActionSetVolume
	ActionEject
	ActionPlayFile
	ActionSeek
	ActionRenameFile
)

// Action is the work for an adapter. Track is used by ActionPlayTrack.
// Path is used by ActionPlayFile and ActionRenameFile. Level is used by ActionSetVolume. ActionEject means stop the player, then eject.
// Position is used by ActionSeek.
type Action struct {
	Kind  ActionKind
	Track int
	Level int
	// Max is the highest volume level, sent with a volume.
	Max  int
	Path string

	Position time.Duration
}

// Event is something an adapter reports to the player.
type Event interface{ event() }

// DiscChanged reports a new disc, or no disc when Disc is nil.
type DiscChanged struct{ Disc *Disc }

// DriveStateChanged reports what the drive is doing.
type DriveStateChanged struct{ State DriveState }

// TrackLoaded reports that the requested track started to play.
type TrackLoaded struct{}

// TrackChanged reports that the player moved to another track by itself.
type TrackChanged struct{ Track int }

// PositionChanged reports the playing position.
type PositionChanged struct{ Position time.Duration }

// LengthKnown reports how long the current file is.
type LengthKnown struct{ Length time.Duration }

// PlaybackEnded reports that the disc or the current file finished.
type PlaybackEnded struct{}

// FileFailed reports that the current file cannot be played.
type FileFailed struct{}

// PlayerFailed reports that the audio player stopped working.
type PlayerFailed struct{}

func (DiscChanged) event()       {}
func (DriveStateChanged) event() {}
func (TrackLoaded) event()       {}
func (TrackChanged) event()      {}
func (PositionChanged) event()   {}
func (LengthKnown) event()       {}
func (PlaybackEnded) event()     {}
func (PlayerFailed) event()      {}
func (FileFailed) event()        {}

// PlaylistFile is the file in the music folder that keeps the playlist.
const PlaylistFile = "Saved.m3u"

// FileEntry is one file or folder inside a folder of the music folder.
type FileEntry struct {
	Name string
	Dir  bool
	Size int64
}
