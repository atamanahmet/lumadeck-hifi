package app

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// Config sets the time limits of slow work. PlayTimeout is longer because
// starting a track can start mpv first, which is slow on a Pi Zero.
type Config struct {
	CommandTimeout time.Duration
	DriveTimeout   time.Duration
	PlayTimeout    time.Duration
}

// Service owns the player state and carries out its actions.
type Service struct {
	audio Audio
	drive Drive
	store VolumeStore
	cfg   Config
	log   *slog.Logger

	// Lock order: refreshMu, then actMu, then mu.
	// actMu keeps the actions sent to the audio player in the order of the state changes.
	refreshMu sync.Mutex
	actMu     sync.Mutex
	mu        sync.Mutex
	player    *domain.Player
	subs      map[*Subscription]struct{}
	meta      discMeta
	library   LibraryInfo
	counter   PlayCounter

	metaSrc   MetaSource
	metaCache MetaCache
	metaReq   chan domain.Disc
	changes   <-chan struct{}
}

// New returns a service. A nil pick makes shuffle random.
func New(audio Audio, drive Drive, store VolumeStore, cfg Config, pick domain.Picker, log *slog.Logger, opts ...Option) *Service {
	if cfg.CommandTimeout <= 0 {
		cfg.CommandTimeout = 3 * time.Second
	}
	if cfg.DriveTimeout <= 0 {
		cfg.DriveTimeout = 20 * time.Second
	}
	if cfg.PlayTimeout <= 0 {
		cfg.PlayTimeout = 15 * time.Second
	}
	if log == nil {
		log = slog.Default()
	}
	level, highest := store.Load()
	player := domain.NewPlayer(level, pick)
	if _, err := player.SetVolumeMax(highest); err != nil {
		log.Warn("highest volume not used", "error", err)
	}
	s := &Service{
		audio:  audio,
		drive:  drive,
		store:  store,
		cfg:    cfg,
		log:    log,
		player: player,
		subs:   map[*Subscription]struct{}{},
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Run handles audio events until ctx ends.
func (s *Service) Run(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	if s.metaSrc != nil {
		wg.Go(func() { s.metaLoop(ctx) })
	}
	if s.changes != nil {
		wg.Go(func() { s.changeLoop(ctx) })
	}
	events := s.audio.Events()
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-events:
			s.onAudio(e)
		}
	}
}

// State returns the current state.
func (s *Service) State() domain.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.player.State()
}

// Disc returns the current disc, or false when there is none.
func (s *Service) Disc() (domain.Disc, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.discLocked()
	if d == nil {
		return domain.Disc{}, false
	}
	return *d, true
}

// Subscribe adds a subscriber. It receives nothing until SetTopics is called.
func (s *Service) Subscribe() *Subscription {
	sub := newSubscription()
	s.mu.Lock()
	s.subs[sub] = struct{}{}
	s.mu.Unlock()
	return sub
}

// Unsubscribe removes a subscriber.
func (s *Service) Unsubscribe(sub *Subscription) {
	s.mu.Lock()
	delete(s.subs, sub)
	s.mu.Unlock()
}

// SetTopics sets what a subscriber receives and queues the current state, disc
// and library revision.
func (s *Service) SetTopics(sub *Subscription, t Topics) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sub.setTopics(t, s.player.State(), s.discLocked(), s.library)
}

// PublishLibrary tells subscribers the revision of the song list.
func (s *Service) PublishLibrary(revision int64) {
	s.publishLibrary(func(i *LibraryInfo) { i.Revision = revision })
}

// PublishPlaylist tells subscribers the revision of the playlist.
func (s *Service) PublishPlaylist(revision int64) {
	s.publishLibrary(func(i *LibraryInfo) { i.PlaylistRevision = revision })
}

// PublishPlayed tells subscribers the new play count of a song.
func (s *Service) PublishPlayed(path string, plays int) {
	s.publishLibrary(func(i *LibraryInfo) { i.Played = &Played{Path: path, Plays: plays} })
}

func (s *Service) publishLibrary(change func(*LibraryInfo)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.library)
	for sub := range s.subs {
		sub.putLibrary(s.library)
	}
}

// CountPlays sets where played files are counted. Call it before Run.
func (s *Service) CountPlays(counter PlayCounter) {
	s.counter = counter
}

// countIfHeard counts the current file once, when enough of it was heard.
func (s *Service) countIfHeard(path string, heard time.Duration, ended bool) {
	if s.counter == nil || !ended && !domain.CountsAsPlay(heard, s.counter.Length(path)) {
		return
	}
	s.mu.Lock()
	first := s.player.State().Path == path && s.player.MarkCounted()
	s.mu.Unlock()
	if first {
		s.counter.Count(path)
	}
}

// Play starts or resumes playback. Track 0 means resume, or start at track 1.
func (s *Service) Play(track int) (domain.State, error) {
	if s.needsRefresh(track) {
		s.refresh()
	}
	return s.command(func(p *domain.Player) (domain.Action, error) { return p.Play(track) })
}

// PlayFiles plays music files in the given order, starting at index. The caller
// checks that the files exist.
func (s *Service) PlayFiles(paths []string, index int) (domain.State, error) {
	return s.command(func(p *domain.Player) (domain.Action, error) { return p.PlayFiles(paths, index) })
}

// Forget takes deleted files and folders out of the queue.
func (s *Service) Forget(paths []string) {
	s.command(func(p *domain.Player) (domain.Action, error) { return p.Forget(paths), nil })
}

// Rename gives queued files the new path of a renamed folder.
func (s *Service) Rename(from, to string) {
	s.command(func(p *domain.Player) (domain.Action, error) { return p.Rename(from, to), nil })
}

// Pause pauses playback.
func (s *Service) Pause() (domain.State, error) {
	return s.command(func(p *domain.Player) (domain.Action, error) { return p.Pause() })
}

// Stop stops playback.
func (s *Service) Stop() (domain.State, error) {
	return s.command(func(p *domain.Player) (domain.Action, error) { return p.Stop() })
}

// Next starts the next track.
func (s *Service) Next() (domain.State, error) {
	if s.needsRefresh(0) {
		s.refresh()
	}
	return s.command(func(p *domain.Player) (domain.Action, error) { return p.Next() })
}

// Prev starts the previous track.
func (s *Service) Prev() (domain.State, error) {
	return s.command(func(p *domain.Player) (domain.Action, error) { return p.Prev() })
}

// Seek moves the current file to pos.
func (s *Service) Seek(pos time.Duration) (domain.State, error) {
	return s.command(func(p *domain.Player) (domain.Action, error) { return p.Seek(pos) })
}

// SetVolume sets the volume level.
func (s *Service) SetVolume(level int) (domain.State, error) {
	return s.command(func(p *domain.Player) (domain.Action, error) { return p.SetVolume(level) })
}

// SetVolumeMax sets the highest volume level that may be set.
func (s *Service) SetVolumeMax(highest int) (domain.State, error) {
	return s.command(func(p *domain.Player) (domain.Action, error) { return p.SetVolumeMax(highest) })
}

// SetShuffle turns shuffle on or off.
func (s *Service) SetShuffle(on bool) (domain.State, error) {
	return s.command(func(p *domain.Player) (domain.Action, error) {
		p.SetShuffle(on)
		return domain.Action{}, nil
	})
}

// Eject stops playback and ejects the disc.
func (s *Service) Eject() (domain.State, error) {
	return s.command(func(p *domain.Player) (domain.Action, error) { return p.Eject() })
}

func (s *Service) discLocked() *domain.Disc {
	d, ok := s.player.Disc()
	if !ok {
		return nil
	}
	d.Meta = s.meta.meta
	return &d
}

// needsRefresh tells whether the disc must be read before a play command.
func (s *Service) needsRefresh(track int) bool {
	st := s.State()
	if track == 0 && st.Path != "" {
		return false
	}
	return st.Status == domain.StatusStopped || st.Drive != domain.DriveReady
}

func (s *Service) command(fn func(*domain.Player) (domain.Action, error)) (domain.State, error) {
	s.actMu.Lock()
	defer s.actMu.Unlock()
	s.mu.Lock()
	before := s.player.State()
	a, err := fn(s.player)
	st := s.player.State()
	s.publishLocked(before, st)
	s.mu.Unlock()
	if a.Kind != domain.ActionNone {
		s.run(a)
	}
	return st, err
}

func (s *Service) handle(e domain.Event, holdsAct bool) {
	if !holdsAct {
		s.actMu.Lock()
		defer s.actMu.Unlock()
	}
	s.mu.Lock()
	before := s.player.State()
	a := s.player.Apply(e)
	s.publishLocked(before, s.player.State())
	s.mu.Unlock()
	if a.Kind != domain.ActionNone {
		s.run(a)
	}
}

func (s *Service) publishLocked(before, after domain.State) {
	b, a := before, after
	b.Position, a.Position = 0, 0
	if b != a {
		for sub := range s.subs {
			sub.putState(after)
		}
	}
	if before.DiscID != after.DiscID {
		s.startMetaLocked()
		d := s.discLocked()
		for sub := range s.subs {
			sub.putDisc(d)
		}
	}
}

func (s *Service) run(a domain.Action) {
	timeout := s.cfg.CommandTimeout
	if a.Kind == domain.ActionPlayTrack || a.Kind == domain.ActionPlayFile {
		timeout = s.cfg.PlayTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var err error
	switch a.Kind {
	case domain.ActionPlayTrack:
		err = s.audio.PlayTrack(ctx, a.Track)
	case domain.ActionPlayFile:
		err = s.audio.PlayFile(ctx, a.Path)
	case domain.ActionRenameFile:
		s.audio.Renamed(a.Path)
	case domain.ActionPause:
		err = s.audio.Pause(ctx)
	case domain.ActionResume:
		err = s.audio.Resume(ctx)
	case domain.ActionStop:
		err = s.audio.Stop(ctx)
	case domain.ActionSetVolume:
		err = s.audio.SetVolume(ctx, a.Level)
		if saveErr := s.store.Save(a.Level, a.Max); saveErr != nil {
			s.log.Warn("volume not saved", "error", saveErr)
		}
	case domain.ActionEject:
		s.eject(ctx)
		return
	case domain.ActionSeek:
		err = s.audio.Seek(ctx, a.Position)
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			s.log.Warn("seek failed", "error", err)
			return
		}
		if err == nil {
			s.onPosition(a.Position)
		}
	}
	if err != nil {
		s.audioError(err)
	}
}

func (s *Service) audioError(err error) {
	s.log.Warn("audio command failed", "error", err)
	if errors.Is(err, context.DeadlineExceeded) && s.State().Path == "" {
		s.handle(domain.DriveStateChanged{State: domain.DriveNotAnswering}, true)
		return
	}
	s.handle(domain.PlayerFailed{}, true)
}

func (s *Service) eject(ctx context.Context) {
	if s.State().Path == "" {
		if err := s.audio.Stop(ctx); err != nil {
			s.audioError(err)
			return
		}
	}
	dctx, cancel := context.WithTimeout(context.Background(), s.cfg.DriveTimeout)
	defer cancel()
	if err := s.drive.Eject(dctx); err != nil {
		s.driveError(err)
		return
	}
	s.handle(domain.DiscChanged{}, true)
}

func (s *Service) driveError(err error) {
	s.log.Warn("drive command failed", "error", err)
	switch {
	case errors.Is(err, domain.ErrNoDisc):
		s.handle(domain.DiscChanged{}, true)
	case errors.Is(err, domain.ErrDriveLost):
		s.handle(domain.DriveStateChanged{State: domain.DriveLost}, true)
	default:
		s.handle(domain.DriveStateChanged{State: domain.DriveNotAnswering}, true)
	}
}

func (s *Service) refresh() {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	s.handle(domain.DriveStateChanged{State: domain.DriveReading}, false)
	ctx, cancel := context.WithTimeout(context.Background(), s.cfg.DriveTimeout)
	defer cancel()
	disc, err := s.drive.Disc(ctx)
	if err != nil {
		s.log.Warn("disc not read", "error", err)
		s.handleDriveResult(err)
		return
	}
	if cur, ok := s.Disc(); ok && cur.ID == disc.ID {
		s.handle(domain.DriveStateChanged{State: domain.DriveReady}, false)
		return
	}
	s.handle(domain.DiscChanged{Disc: &disc}, false)
}

func (s *Service) handleDriveResult(err error) {
	switch {
	case errors.Is(err, domain.ErrNoDisc):
		s.handle(domain.DiscChanged{}, false)
	case errors.Is(err, domain.ErrDriveLost):
		s.handle(domain.DriveStateChanged{State: domain.DriveLost}, false)
	default:
		s.handle(domain.DriveStateChanged{State: domain.DriveNotAnswering}, false)
	}
}

func (s *Service) onAudio(e AudioEvent) {
	st := s.State()
	switch e.Kind {
	case AudioDied:
		s.handle(domain.PlayerFailed{}, false)
	case AudioStarted:
		if st.Status == domain.StatusLoading && st.Track == e.Track && st.Path == e.Path {
			s.handle(domain.TrackLoaded{}, false)
		}
	case AudioTrackChanged:
		s.handle(domain.TrackChanged{Track: e.Track}, false)
	case AudioLength:
		if st.Path == e.Path {
			s.handle(domain.LengthKnown{Length: e.Length}, false)
		}
	case AudioPosition:
		s.onPosition(e.Position)
		if st.Path != "" && st.Status == domain.StatusPlaying {
			s.countIfHeard(st.Path, e.Position, false)
		}
	case AudioEnded:
		switch {
		case st.Path != e.Path:
		case st.Path != "":
			s.countIfHeard(st.Path, 0, true)
			s.handle(domain.PlaybackEnded{}, false)
		default:
			s.onEnded(st)
		}
	case AudioFailed:
		switch {
		case st.Path != e.Path:
		case st.Path != "":
			s.handle(domain.FileFailed{}, false)
		case st.Status != domain.StatusStopped:
			s.handle(domain.DriveStateChanged{State: domain.DriveLost}, false)
		}
	}
}

func (s *Service) onEnded(st domain.State) {
	if st.Status == domain.StatusStopped {
		return
	}
	d, ok := s.Disc()
	if ok && st.Track == len(d.Tracks) {
		s.handle(domain.PlaybackEnded{}, false)
		return
	}
	s.handle(domain.DriveStateChanged{State: domain.DriveLost}, false)
}

func (s *Service) onPosition(discTime time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.player.State()
	if st.Status != domain.StatusPlaying && st.Status != domain.StatusPaused {
		return
	}
	pos := discTime
	if st.Path == "" {
		d, ok := s.player.Disc()
		if !ok || st.Track < 1 || st.Track > len(d.Tracks) {
			return
		}
		for _, t := range d.Tracks[:st.Track-1] {
			pos -= t.Length
		}
		pos = max(pos, 0)
	}
	s.player.Apply(domain.PositionChanged{Position: pos})
	p := Position{Track: st.Track, Path: st.Path, Position: pos}
	for sub := range s.subs {
		sub.putPosition(p)
	}
}
