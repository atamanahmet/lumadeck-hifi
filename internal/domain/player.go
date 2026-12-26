package domain

import (
	"math/rand/v2"
	"slices"
	"time"
)

// Picker returns a number in [0, n). It chooses the next shuffled track.
type Picker func(n int) int

// Player is the player state machine. It is not safe for concurrent use, so
// callers must guard it with a lock.
type Player struct {
	status       Status
	track        int
	position     time.Duration
	volume       int
	shuffle      bool
	drive        DriveState
	disc         *Disc
	err          error
	pausePending bool
	played       map[int]bool
	history      []int
	pick         Picker
}

// NewPlayer returns a stopped player with no disc. A nil pick uses a random source.
func NewPlayer(volume int, pick Picker) *Player {
	if pick == nil {
		pick = rand.IntN
	}
	return &Player{
		status: StatusStopped,
		volume: min(max(volume, 0), MaxVolume),
		drive:  DriveNoDisc,
		played: map[int]bool{},
		pick:   pick,
	}
}

// State returns a copy of the current state.
func (p *Player) State() State {
	s := State{
		Status:   p.status,
		Track:    p.track,
		Position: p.position,
		Volume:   p.volume,
		Shuffle:  p.shuffle,
		Drive:    p.drive,
		Err:      p.err,
	}
	if p.disc != nil {
		s.DiscID = p.disc.ID
	}
	return s
}

// Disc returns a copy of the current disc, or false when there is none.
func (p *Player) Disc() (Disc, bool) {
	if p.disc == nil {
		return Disc{}, false
	}
	d := *p.disc
	d.Tracks = slices.Clone(p.disc.Tracks)
	return d, true
}

// Play resumes when track is 0 and the player is paused, starts track 1 when it
// is stopped, and starts the given track otherwise.
func (p *Player) Play(track int) (Action, error) {
	if err := p.ready(); err != nil {
		return Action{}, err
	}
	if p.status == StatusLoading {
		if track != 0 {
			return Action{}, ErrBusy
		}
		p.pausePending = false
		return Action{}, nil
	}
	if track == 0 {
		switch p.status {
		case StatusPlaying:
			return Action{}, nil
		case StatusPaused:
			p.status = StatusPlaying
			return Action{Kind: ActionResume}, nil
		}
		track = 1
	}
	return p.start(track)
}

// Pause pauses at once, or after loading when a track is loading.
func (p *Player) Pause() (Action, error) {
	switch p.status {
	case StatusPlaying:
		p.status = StatusPaused
		return Action{Kind: ActionPause}, nil
	case StatusLoading:
		p.pausePending = true
	}
	return Action{}, nil
}

// Stop stops playback. It does nothing when already stopped.
func (p *Player) Stop() (Action, error) {
	return p.halt(), nil
}

// Next starts the next track. With shuffle it picks a track not played yet.
func (p *Player) Next() (Action, error) {
	if err := p.ready(); err != nil {
		return Action{}, err
	}
	if p.status == StatusLoading {
		return Action{}, ErrBusy
	}
	if p.shuffle {
		return p.nextShuffled()
	}
	return p.start(p.track + 1)
}

// Prev starts the previous track. With shuffle it goes back through played tracks.
func (p *Player) Prev() (Action, error) {
	if err := p.ready(); err != nil {
		return Action{}, err
	}
	if p.status == StatusLoading {
		return Action{}, ErrBusy
	}
	if p.shuffle {
		return p.prevShuffled()
	}
	return p.start(p.track - 1)
}

// SetVolume sets the volume level from 0 to MaxVolume.
func (p *Player) SetVolume(level int) (Action, error) {
	if level < 0 || level > MaxVolume {
		return Action{}, ErrInvalidVolume
	}
	if level == p.volume {
		return Action{}, nil
	}
	p.volume = level
	return Action{Kind: ActionSetVolume, Level: level}, nil
}

// SetShuffle turns shuffle on or off. Both start a new shuffle round.
func (p *Player) SetShuffle(on bool) {
	if on == p.shuffle {
		return
	}
	p.shuffle = on
	p.resetShuffle()
	if on && p.track != 0 {
		p.record(p.track)
	}
}

// Eject stops playback and asks for the disc to be ejected.
func (p *Player) Eject() (Action, error) {
	switch p.drive {
	case DriveLost:
		return Action{}, ErrDriveLost
	case DriveNotAnswering:
		return Action{}, ErrDriveNotAnswering
	}
	p.markStopped()
	return Action{Kind: ActionEject}, nil
}

// Apply updates the player from an adapter event and returns the work to do.
func (p *Player) Apply(e Event) Action {
	switch e := e.(type) {
	case DiscChanged:
		return p.discChanged(e.Disc)
	case DriveStateChanged:
		return p.driveChanged(e.State)
	case TrackLoaded:
		return p.trackLoaded()
	case TrackChanged:
		return p.trackChanged(e.Track)
	case PositionChanged:
		if p.status == StatusPlaying || p.status == StatusPaused {
			p.position = e.Position
		}
	case PlaybackEnded:
		p.markStopped()
	case PlayerFailed:
		if p.status != StatusStopped {
			p.markStopped()
			p.err = ErrPlayerUnavailable
		}
	}
	return Action{}
}

func (p *Player) ready() error {
	switch p.drive {
	case DriveReady:
		if p.disc == nil {
			return ErrNoDisc
		}
		return nil
	case DriveReading:
		return ErrBusy
	case DriveLost:
		return ErrDriveLost
	case DriveNotAnswering:
		return ErrDriveNotAnswering
	}
	return ErrNoDisc
}

func (p *Player) begin(track int) (Action, error) {
	if track < 1 || track > len(p.disc.Tracks) {
		return Action{}, ErrNoSuchTrack
	}
	p.status = StatusLoading
	p.track = track
	p.position = 0
	p.err = nil
	p.pausePending = false
	return Action{Kind: ActionPlayTrack, Track: track}, nil
}

func (p *Player) start(track int) (Action, error) {
	a, err := p.begin(track)
	if err == nil {
		p.record(track)
	}
	return a, err
}

func (p *Player) nextShuffled() (Action, error) {
	var left []int
	for n := 1; n <= len(p.disc.Tracks); n++ {
		if !p.played[n] {
			left = append(left, n)
		}
	}
	if len(left) == 0 {
		return Action{}, ErrNoSuchTrack
	}
	i := p.pick(len(left))
	if i < 0 || i >= len(left) {
		i = 0
	}
	return p.start(left[i])
}

func (p *Player) prevShuffled() (Action, error) {
	if p.track == 0 || len(p.history) < 2 {
		return Action{}, ErrNoSuchTrack
	}
	prev := p.history[len(p.history)-2]
	a, err := p.begin(prev)
	if err == nil {
		p.history = p.history[:len(p.history)-1]
	}
	return a, err
}

func (p *Player) record(track int) {
	if !p.shuffle {
		return
	}
	p.played[track] = true
	if n := len(p.history); n == 0 || p.history[n-1] != track {
		p.history = append(p.history, track)
	}
}

func (p *Player) resetShuffle() {
	p.played = map[int]bool{}
	p.history = nil
}

func (p *Player) markStopped() {
	p.status = StatusStopped
	p.track = 0
	p.position = 0
	p.pausePending = false
}

func (p *Player) halt() Action {
	if p.status == StatusStopped {
		return Action{}
	}
	p.markStopped()
	return Action{Kind: ActionStop}
}

func (p *Player) discChanged(d *Disc) Action {
	a := p.halt()
	p.resetShuffle()
	p.err = nil
	if d == nil {
		p.disc = nil
		p.drive = DriveNoDisc
		return a
	}
	c := *d
	c.Tracks = slices.Clone(d.Tracks)
	p.disc = &c
	p.drive = DriveReady
	return a
}

func (p *Player) driveChanged(s DriveState) Action {
	p.drive = s
	var cause error
	switch s {
	case DriveLost:
		cause = ErrDriveLost
	case DriveNotAnswering:
		cause = ErrDriveNotAnswering
	default:
		return Action{}
	}
	if p.status == StatusStopped {
		return Action{}
	}
	a := p.halt()
	p.err = cause
	return a
}

func (p *Player) trackLoaded() Action {
	if p.status != StatusLoading {
		return Action{}
	}
	if p.pausePending {
		p.pausePending = false
		p.status = StatusPaused
		return Action{Kind: ActionPause}
	}
	p.status = StatusPlaying
	return Action{}
}

func (p *Player) trackChanged(track int) Action {
	if p.status != StatusPlaying && p.status != StatusPaused {
		return Action{}
	}
	if p.disc == nil || track < 1 || track > len(p.disc.Tracks) {
		return Action{}
	}
	if p.shuffle && p.status == StatusPlaying {
		if track == p.track {
			return Action{}
		}
		a, err := p.nextShuffled()
		if err != nil {
			return p.halt()
		}
		return a
	}
	p.track = track
	p.position = 0
	p.record(track)
	return Action{}
}
