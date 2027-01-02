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
	length       time.Duration
	volume       int
	volumeMax    int
	shuffle      bool
	drive        DriveState
	disc         *Disc
	err          error
	pausePending bool
	played       map[int]bool
	history      []int
	pick         Picker
	// queue holds the files to play. It is nil when the source is the disc.
	// With a queue, track is the 1 based position in it.
	queue []string
	// counted is set once the current file was counted as played.
	counted bool
}

// NewPlayer returns a stopped player with no disc. A nil pick uses a random source.
func NewPlayer(volume int, pick Picker) *Player {
	if pick == nil {
		pick = rand.IntN
	}
	return &Player{
		status:    StatusStopped,
		volume:    min(max(volume, 0), MaxVolume),
		volumeMax: MaxVolume,
		drive:     DriveNoDisc,
		played:    map[int]bool{},
		pick:      pick,
	}
}

// State returns a copy of the current state.
func (p *Player) State() State {
	s := State{
		Status:    p.status,
		Track:     p.track,
		Position:  p.position,
		Length:    p.length,
		Volume:    p.volume,
		VolumeMax: p.volumeMax,
		Shuffle:   p.shuffle,
		Drive:     p.drive,
		Err:       p.err,
	}
	if p.disc != nil {
		s.DiscID = p.disc.ID
	}
	if p.queue != nil {
		s.Track, s.Path = 0, p.queue[p.track-1]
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
// is stopped, and starts the given disc track otherwise.
func (p *Player) Play(track int) (Action, error) {
	check := p.ready
	if track != 0 {
		check = p.driveReady
	}
	if err := check(); err != nil {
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
	if p.queue != nil {
		if track < 1 || track > len(p.disc.Tracks) {
			return Action{}, ErrNoSuchTrack
		}
		p.queue = nil
		p.resetShuffle()
	}
	return p.start(track)
}

// PlayFiles plays the files in the given order, starting at index.
func (p *Player) PlayFiles(paths []string, index int) (Action, error) {
	if p.status == StatusLoading {
		return Action{}, ErrBusy
	}
	if index < 0 || index >= len(paths) {
		return Action{}, ErrNoSuchTrack
	}
	p.queue = slices.Clone(paths)
	p.resetShuffle()
	return p.start(index + 1)
}

// Forget takes deleted files and folders out of the queue. Playback stops when
// the current file is one of them.
func (p *Player) Forget(removed []string) Action {
	if p.queue == nil {
		return Action{}
	}
	gone := func(path string) bool { return Covers(removed, path) }
	if gone(p.queue[p.track-1]) {
		return p.halt()
	}
	before := len(p.queue)
	track := 1
	for _, path := range p.queue[:p.track-1] {
		if !gone(path) {
			track++
		}
	}
	p.queue = slices.DeleteFunc(p.queue, gone)
	p.track = track
	if len(p.queue) != before {
		p.resetShuffle()
		p.record(track)
	}
	return Action{}
}

// Rename gives queued files the new path of a renamed folder. Playback goes on.
func (p *Player) Rename(from, to string) Action {
	if p.queue == nil {
		return Action{}
	}
	current := p.queue[p.track-1]
	for i, path := range p.queue {
		p.queue[i] = Renamed(path, from, to)
	}
	if p.queue[p.track-1] == current || p.status == StatusStopped {
		return Action{}
	}
	return Action{Kind: ActionRenameFile, Path: p.queue[p.track-1]}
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

// Seek moves the current file to pos. The disc cannot seek.
func (p *Player) Seek(pos time.Duration) (Action, error) {
	if p.status == StatusLoading {
		return Action{}, ErrBusy
	}
	if p.queue == nil {
		return Action{}, ErrNotSeekable
	}
	p.position = pos
	return Action{Kind: ActionSeek, Position: pos}, nil
}

// SetVolume sets the volume level from 0 to MaxVolume. A level above the
// highest allowed one gives the highest allowed one.
func (p *Player) SetVolume(level int) (Action, error) {
	if level < 0 || level > MaxVolume {
		return Action{}, ErrInvalidVolume
	}
	level = min(level, p.volumeMax)
	if level == p.volume {
		return Action{}, nil
	}
	p.volume = level
	return Action{Kind: ActionSetVolume, Level: level, Max: p.volumeMax}, nil
}

// SetVolumeMax sets the highest level that may be set, from 1 to MaxVolume. A
// louder volume comes down to it.
func (p *Player) SetVolumeMax(highest int) (Action, error) {
	if highest < 1 || highest > MaxVolume {
		return Action{}, ErrInvalidVolumeMax
	}
	if highest == p.volumeMax {
		return Action{}, nil
	}
	p.volumeMax = highest
	p.volume = min(p.volume, highest)
	return Action{Kind: ActionSetVolume, Level: p.volume, Max: highest}, nil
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

// Eject stops disc playback and asks for the disc to be ejected.
func (p *Player) Eject() (Action, error) {
	switch p.drive {
	case DriveLost:
		return Action{}, ErrDriveLost
	case DriveNotAnswering:
		return Action{}, ErrDriveNotAnswering
	}
	if p.queue == nil {
		p.markStopped()
	}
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
	case LengthKnown:
		if p.queue != nil {
			p.length = e.Length
		}
	case PlaybackEnded:
		return p.ended()
	case FileFailed:
		if p.queue != nil {
			p.markStopped()
			p.err = ErrNoSuchFile
		}
	case PlayerFailed:
		if p.status != StatusStopped {
			p.markStopped()
			p.err = ErrPlayerUnavailable
		}
	}
	return Action{}
}

// MarkCounted marks the current file as counted. It returns false when that was
// done already or no file is loaded.
func (p *Player) MarkCounted() bool {
	if p.queue == nil || p.counted || p.status == StatusLoading {
		return false
	}
	p.counted = true
	return true
}

// ended starts the next file of the queue, or stops.
func (p *Player) ended() Action {
	if p.queue == nil {
		p.markStopped()
		return Action{}
	}
	if p.status != StatusPlaying && p.status != StatusPaused {
		return Action{}
	}
	var a Action
	var err error
	if p.shuffle {
		a, err = p.nextShuffled()
	} else {
		a, err = p.start(p.track + 1)
	}
	if err != nil {
		p.markStopped()
		return Action{}
	}
	return a
}

// ready tells whether the current source can play.
func (p *Player) ready() error {
	if p.queue != nil {
		return nil
	}
	return p.driveReady()
}

func (p *Player) driveReady() error {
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
	if track < 1 || track > p.count() {
		return Action{}, ErrNoSuchTrack
	}
	p.status = StatusLoading
	p.track = track
	p.position = 0
	p.length = 0
	p.err = nil
	p.pausePending = false
	p.counted = false
	if p.queue != nil {
		return Action{Kind: ActionPlayFile, Path: p.queue[track-1]}, nil
	}
	return Action{Kind: ActionPlayTrack, Track: track}, nil
}

// count is the number of tracks of the current source.
func (p *Player) count() int {
	if p.queue != nil {
		return len(p.queue)
	}
	return len(p.disc.Tracks)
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
	for n := 1; n <= p.count(); n++ {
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
	p.length = 0
	p.pausePending = false
	if p.queue != nil {
		p.queue = nil
		p.resetShuffle()
	}
}

func (p *Player) halt() Action {
	if p.status == StatusStopped {
		return Action{}
	}
	p.markStopped()
	return Action{Kind: ActionStop}
}

func (p *Player) discChanged(d *Disc) Action {
	var a Action
	if p.queue == nil {
		a = p.halt()
		p.resetShuffle()
		p.err = nil
	}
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
	if p.status == StatusStopped || p.queue != nil {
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
	if p.queue != nil || p.status != StatusPlaying && p.status != StatusPaused {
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
