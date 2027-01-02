package domain

import (
	"errors"
	"testing"
	"time"
)

func discOf(n int) *Disc {
	d := &Disc{ID: "disc-1"}
	for i := 1; i <= n; i++ {
		d.Tracks = append(d.Tracks, Track{Number: i, Length: time.Minute})
	}
	return d
}

func newReady(tracks int, pick Picker) *Player {
	p := NewPlayer(80, pick)
	p.Apply(DiscChanged{Disc: discOf(tracks)})
	return p
}

func playLoaded(t *testing.T, p *Player, track int) {
	t.Helper()
	if _, err := p.Play(track); err != nil {
		t.Fatalf("Play(%d) error = %v, want nil", track, err)
	}
	p.Apply(TrackLoaded{})
}

func nextLoaded(t *testing.T, p *Player) int {
	t.Helper()
	if _, err := p.Next(); err != nil {
		t.Fatalf("Next() error = %v, want nil", err)
	}
	p.Apply(TrackLoaded{})
	return p.State().Track
}

func check[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func wantErr(t *testing.T, what string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s error = %v, want %v", what, got, want)
	}
}

type scriptedPick struct {
	sizes  []int
	answer int
}

func (s *scriptedPick) pick(n int) int {
	s.sizes = append(s.sizes, n)
	return s.answer
}

func TestPlayStartsTrackOneWhenStopped(t *testing.T) {
	p := newReady(3, nil)

	a, err := p.Play(0)

	if err != nil {
		t.Fatalf("Play(0) error = %v, want nil", err)
	}
	check(t, "action", a, Action{Kind: ActionPlayTrack, Track: 1})
	check(t, "status", p.State().Status, StatusLoading)
	check(t, "track", p.State().Track, 1)
}

func TestPlayWithTrackOutOfRangeChangesNothing(t *testing.T) {
	p := newReady(3, nil)

	for _, track := range []int{4, -1} {
		_, err := p.Play(track)
		wantErr(t, "Play", err, ErrNoSuchTrack)
	}

	check(t, "status", p.State().Status, StatusStopped)
}

func TestCommandsRefusedWhenDriveNotReady(t *testing.T) {
	cases := []struct {
		name  string
		drive DriveState
		want  error
	}{
		{"reading", DriveReading, ErrBusy},
		{"lost", DriveLost, ErrDriveLost},
		{"not answering", DriveNotAnswering, ErrDriveNotAnswering},
		{"no disc", DriveNoDisc, ErrNoDisc},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := newReady(3, nil)
			p.Apply(DriveStateChanged{State: c.drive})

			_, errPlay := p.Play(0)
			_, errNext := p.Next()
			_, errPrev := p.Prev()

			wantErr(t, "Play", errPlay, c.want)
			wantErr(t, "Next", errNext, c.want)
			wantErr(t, "Prev", errPrev, c.want)
		})
	}
}

func TestPlayRefusedWithoutDisc(t *testing.T) {
	p := NewPlayer(80, nil)

	_, err := p.Play(0)

	wantErr(t, "Play", err, ErrNoDisc)
}

func TestTrackChangesRefusedWhileLoading(t *testing.T) {
	p := newReady(3, nil)
	p.Play(1)

	_, errPlay := p.Play(2)
	_, errNext := p.Next()
	_, errPrev := p.Prev()

	wantErr(t, "Play(2)", errPlay, ErrBusy)
	wantErr(t, "Next", errNext, ErrBusy)
	wantErr(t, "Prev", errPrev, ErrBusy)
	check(t, "track", p.State().Track, 1)
}

func TestOtherCommandsAcceptedWhileLoading(t *testing.T) {
	p := newReady(3, nil)
	p.Play(1)

	_, errPause := p.Pause()
	_, errVolume := p.SetVolume(10)
	p.SetShuffle(true)
	a, errStop := p.Stop()

	if errPause != nil || errVolume != nil || errStop != nil {
		t.Fatalf("errors = %v, %v, %v, want nil", errPause, errVolume, errStop)
	}
	check(t, "stop action", a, Action{Kind: ActionStop})
	check(t, "status", p.State().Status, StatusStopped)
}

func TestEjectAcceptedWhileLoading(t *testing.T) {
	p := newReady(3, nil)
	p.Play(1)

	a, err := p.Eject()

	if err != nil {
		t.Fatalf("Eject() error = %v, want nil", err)
	}
	check(t, "action", a, Action{Kind: ActionEject})
	check(t, "status", p.State().Status, StatusStopped)
}

func TestPauseWhileLoadingPausesAfterLoad(t *testing.T) {
	p := newReady(3, nil)
	p.Play(1)

	a, _ := p.Pause()
	check(t, "pause action while loading", a, Action{})
	check(t, "status while loading", p.State().Status, StatusLoading)

	a = p.Apply(TrackLoaded{})

	check(t, "action after load", a, Action{Kind: ActionPause})
	check(t, "status after load", p.State().Status, StatusPaused)
}

func TestPlayWhileLoadingCancelsPendingPause(t *testing.T) {
	p := newReady(3, nil)
	p.Play(1)
	p.Pause()

	p.Play(0)
	a := p.Apply(TrackLoaded{})

	check(t, "action", a, Action{})
	check(t, "status", p.State().Status, StatusPlaying)
}

func TestPauseAndResume(t *testing.T) {
	p := newReady(3, nil)
	playLoaded(t, p, 2)

	a, _ := p.Pause()
	check(t, "pause action", a, Action{Kind: ActionPause})
	check(t, "status", p.State().Status, StatusPaused)

	a, _ = p.Pause()
	check(t, "second pause action", a, Action{})

	a, _ = p.Play(0)
	check(t, "resume action", a, Action{Kind: ActionResume})
	check(t, "status", p.State().Status, StatusPlaying)
	check(t, "track", p.State().Track, 2)

	a, _ = p.Play(0)
	check(t, "play while playing action", a, Action{})
}

func TestNextAndPrevInOrder(t *testing.T) {
	p := newReady(3, nil)
	playLoaded(t, p, 2)

	a, err := p.Next()
	if err != nil {
		t.Fatalf("Next() error = %v, want nil", err)
	}
	check(t, "next action", a, Action{Kind: ActionPlayTrack, Track: 3})
	p.Apply(TrackLoaded{})

	_, err = p.Next()
	wantErr(t, "Next on last track", err, ErrNoSuchTrack)
	check(t, "track after refused next", p.State().Track, 3)

	a, _ = p.Prev()
	check(t, "prev action", a, Action{Kind: ActionPlayTrack, Track: 2})
	p.Apply(TrackLoaded{})
	p.Prev()
	p.Apply(TrackLoaded{})

	_, err = p.Prev()
	wantErr(t, "Prev on first track", err, ErrNoSuchTrack)
	check(t, "track", p.State().Track, 1)
}

func TestNextFromStoppedStartsFirstTrackAndPrevRefuses(t *testing.T) {
	p := newReady(3, nil)

	_, errPrev := p.Prev()
	a, errNext := p.Next()

	wantErr(t, "Prev", errPrev, ErrNoSuchTrack)
	if errNext != nil {
		t.Fatalf("Next() error = %v, want nil", errNext)
	}
	check(t, "next action", a, Action{Kind: ActionPlayTrack, Track: 1})
}

func TestShuffleNextPicksOnlyTracksNotPlayed(t *testing.T) {
	sp := &scriptedPick{}
	p := newReady(4, sp.pick)
	playLoaded(t, p, 2)
	p.SetShuffle(true)

	got := []int{nextLoaded(t, p), nextLoaded(t, p), nextLoaded(t, p)}

	check(t, "first pick", got[0], 1)
	check(t, "second pick", got[1], 3)
	check(t, "third pick", got[2], 4)
	check(t, "candidates asked", len(sp.sizes), 3)
	check(t, "candidates first", sp.sizes[0], 3)
	check(t, "candidates second", sp.sizes[1], 2)
	check(t, "candidates third", sp.sizes[2], 1)
}

func TestShuffleNextEndsWhenAllTracksPlayed(t *testing.T) {
	p := newReady(2, (&scriptedPick{}).pick)
	playLoaded(t, p, 1)
	p.SetShuffle(true)
	nextLoaded(t, p)

	_, err := p.Next()

	wantErr(t, "Next", err, ErrNoSuchTrack)
	check(t, "track", p.State().Track, 2)
}

func TestShuffleIgnoresBadPickerAnswer(t *testing.T) {
	sp := &scriptedPick{answer: 99}
	p := newReady(3, sp.pick)
	playLoaded(t, p, 1)
	p.SetShuffle(true)

	check(t, "track", nextLoaded(t, p), 2)
}

func TestShufflePrevGoesBackThroughPlayedTracks(t *testing.T) {
	p := newReady(4, (&scriptedPick{}).pick)
	playLoaded(t, p, 2)
	p.SetShuffle(true)
	nextLoaded(t, p)
	nextLoaded(t, p)

	for _, want := range []int{1, 2} {
		a, err := p.Prev()
		if err != nil {
			t.Fatalf("Prev() error = %v, want nil", err)
		}
		check(t, "prev action", a, Action{Kind: ActionPlayTrack, Track: want})
		p.Apply(TrackLoaded{})
	}

	_, err := p.Prev()
	wantErr(t, "Prev at start of history", err, ErrNoSuchTrack)
	check(t, "track", p.State().Track, 2)
}

func TestShuffleToggleStartsNewRound(t *testing.T) {
	p := newReady(2, (&scriptedPick{}).pick)
	playLoaded(t, p, 1)
	p.SetShuffle(true)
	nextLoaded(t, p)
	_, err := p.Next()
	wantErr(t, "Next after round", err, ErrNoSuchTrack)

	p.SetShuffle(false)
	p.SetShuffle(true)

	check(t, "track after new round", nextLoaded(t, p), 1)
}

func TestSetVolume(t *testing.T) {
	p := NewPlayer(80, nil)

	a, err := p.SetVolume(40)
	if err != nil {
		t.Fatalf("SetVolume(40) error = %v, want nil", err)
	}
	check(t, "action", a, Action{Kind: ActionSetVolume, Level: 40, Max: 100})
	check(t, "volume", p.State().Volume, 40)

	a, _ = p.SetVolume(40)
	check(t, "action for same level", a, Action{})

	for _, bad := range []int{-1, 101} {
		_, err = p.SetVolume(bad)
		wantErr(t, "SetVolume", err, ErrInvalidVolume)
	}
	check(t, "volume after bad levels", p.State().Volume, 40)
}

func TestNewPlayerClampsVolume(t *testing.T) {
	check(t, "high volume", NewPlayer(150, nil).State().Volume, 100)
	check(t, "low volume", NewPlayer(-5, nil).State().Volume, 0)
}

func TestStop(t *testing.T) {
	p := newReady(3, nil)
	playLoaded(t, p, 2)

	a, _ := p.Stop()
	check(t, "action", a, Action{Kind: ActionStop})
	check(t, "status", p.State().Status, StatusStopped)
	check(t, "track", p.State().Track, 0)

	a, _ = p.Stop()
	check(t, "second stop action", a, Action{})
}

func TestDiscChangedStopsPlaybackAndStartsNewRound(t *testing.T) {
	p := newReady(3, nil)
	playLoaded(t, p, 2)

	a := p.Apply(DiscChanged{Disc: &Disc{ID: "disc-2", Tracks: discOf(5).Tracks}})

	check(t, "action", a, Action{Kind: ActionStop})
	st := p.State()
	check(t, "status", st.Status, StatusStopped)
	check(t, "disc id", st.DiscID, "disc-2")
	check(t, "drive", st.Drive, DriveReady)
	if _, err := p.Play(5); err != nil {
		t.Errorf("Play(5) on the new disc error = %v, want nil", err)
	}
}

func TestDiscRemovedStopsPlayback(t *testing.T) {
	p := newReady(3, nil)
	playLoaded(t, p, 1)

	a := p.Apply(DiscChanged{})

	check(t, "action", a, Action{Kind: ActionStop})
	check(t, "drive", p.State().Drive, DriveNoDisc)
	check(t, "disc id", p.State().DiscID, "")
	_, err := p.Play(0)
	wantErr(t, "Play", err, ErrNoDisc)
}

func TestDiscIsCopiedWhenSet(t *testing.T) {
	d := discOf(3)
	p := NewPlayer(80, nil)
	p.Apply(DiscChanged{Disc: d})

	d.Tracks = d.Tracks[:1]

	if _, err := p.Play(3); err != nil {
		t.Errorf("Play(3) error = %v, want nil", err)
	}
}

func TestDriveLostStopsPlaybackAndReportsError(t *testing.T) {
	p := newReady(3, nil)
	playLoaded(t, p, 2)

	a := p.Apply(DriveStateChanged{State: DriveLost})

	check(t, "action", a, Action{Kind: ActionStop})
	st := p.State()
	check(t, "status", st.Status, StatusStopped)
	check(t, "drive", st.Drive, DriveLost)
	wantErr(t, "state", st.Err, ErrDriveLost)
	_, err := p.Play(0)
	wantErr(t, "Play while lost", err, ErrDriveLost)
}

func TestDriveNotAnsweringStopsPlaybackAndReportsError(t *testing.T) {
	p := newReady(3, nil)
	playLoaded(t, p, 2)

	a := p.Apply(DriveStateChanged{State: DriveNotAnswering})

	check(t, "action", a, Action{Kind: ActionStop})
	wantErr(t, "state", p.State().Err, ErrDriveNotAnswering)
}

func TestDriveLostWhileStoppedSetsNoError(t *testing.T) {
	p := newReady(3, nil)

	a := p.Apply(DriveStateChanged{State: DriveLost})

	check(t, "action", a, Action{})
	check(t, "drive", p.State().Drive, DriveLost)
	if p.State().Err != nil {
		t.Errorf("state error = %v, want nil", p.State().Err)
	}
}

func TestErrorStaysAfterStopAndClearsWhenDriveComesBack(t *testing.T) {
	p := newReady(3, nil)
	playLoaded(t, p, 2)
	p.Apply(DriveStateChanged{State: DriveLost})

	p.Stop()
	wantErr(t, "after stop", p.State().Err, ErrDriveLost)

	p.Apply(DiscChanged{Disc: discOf(3)})
	if p.State().Err != nil {
		t.Errorf("state error after replug = %v, want nil", p.State().Err)
	}
	if _, err := p.Play(0); err != nil {
		t.Errorf("Play(0) after replug error = %v, want nil", err)
	}
}

func TestStartingATrackClearsError(t *testing.T) {
	p := newReady(3, nil)
	playLoaded(t, p, 1)
	p.Apply(PlayerFailed{})
	wantErr(t, "after failure", p.State().Err, ErrPlayerUnavailable)

	p.Play(0)

	if p.State().Err != nil {
		t.Errorf("state error = %v, want nil", p.State().Err)
	}
}

func TestEjectRefusedWhenDriveBroken(t *testing.T) {
	cases := []struct {
		drive DriveState
		want  error
	}{
		{DriveLost, ErrDriveLost},
		{DriveNotAnswering, ErrDriveNotAnswering},
	}
	for _, c := range cases {
		p := newReady(3, nil)
		p.Apply(DriveStateChanged{State: c.drive})

		_, err := p.Eject()

		wantErr(t, "Eject", err, c.want)
	}
}

func TestPositionIgnoredWhenStopped(t *testing.T) {
	p := newReady(3, nil)

	p.Apply(PositionChanged{Position: 5 * time.Second})
	check(t, "position when stopped", p.State().Position, time.Duration(0))

	playLoaded(t, p, 1)
	p.Apply(PositionChanged{Position: 5 * time.Second})
	check(t, "position when playing", p.State().Position, 5*time.Second)
}

func TestTrackLoadedIgnoredUnlessLoading(t *testing.T) {
	p := newReady(3, nil)

	a := p.Apply(TrackLoaded{})

	check(t, "action", a, Action{})
	check(t, "status", p.State().Status, StatusStopped)
}

func TestTrackChangedByPlayerUpdatesTrackAndPosition(t *testing.T) {
	p := newReady(3, nil)
	playLoaded(t, p, 1)

	p.Apply(PositionChanged{Position: 9 * time.Second})
	a := p.Apply(TrackChanged{Track: 2})

	check(t, "action", a, Action{})
	check(t, "track", p.State().Track, 2)
	check(t, "position", p.State().Position, time.Duration(0))
}

func TestTrackChangedWithShuffleStartsARandomUnplayedTrack(t *testing.T) {
	p := newReady(4, func(int) int { return 1 })
	playLoaded(t, p, 1)
	p.SetShuffle(true)

	a := p.Apply(TrackChanged{Track: 2})

	check(t, "action", a, Action{Kind: ActionPlayTrack, Track: 3})
	check(t, "status", p.State().Status, StatusLoading)
	check(t, "track", p.State().Track, 3)
}

func TestTrackChangedWithShuffleStopsWhenEveryTrackWasPlayed(t *testing.T) {
	p := newReady(3, func(int) int { return 0 })
	playLoaded(t, p, 1)
	p.SetShuffle(true)
	for _, want := range []int{2, 3} {
		a, err := p.Next()
		if err != nil {
			t.Fatalf("Next() error = %v, want nil", err)
		}
		check(t, "next action", a, Action{Kind: ActionPlayTrack, Track: want})
		p.Apply(TrackLoaded{})
	}

	a := p.Apply(TrackChanged{Track: 1})

	check(t, "action", a, Action{Kind: ActionStop})
	check(t, "status", p.State().Status, StatusStopped)
}

func TestTrackChangedToTheCurrentTrackIsIgnoredWithShuffle(t *testing.T) {
	p := newReady(3, nil)
	playLoaded(t, p, 2)
	p.SetShuffle(true)

	a := p.Apply(TrackChanged{Track: 2})

	check(t, "action", a, Action{})
	check(t, "status", p.State().Status, StatusPlaying)
}

func TestTrackChangedOutOfRangeIgnored(t *testing.T) {
	p := newReady(3, nil)
	playLoaded(t, p, 1)

	p.Apply(TrackChanged{Track: 9})

	check(t, "track", p.State().Track, 1)
}

func TestPlaybackEndedStops(t *testing.T) {
	p := newReady(3, nil)
	playLoaded(t, p, 3)

	a := p.Apply(PlaybackEnded{})

	check(t, "action", a, Action{})
	check(t, "status", p.State().Status, StatusStopped)
	check(t, "track", p.State().Track, 0)
}

func TestPlayerFailedStopsAndReportsError(t *testing.T) {
	p := newReady(3, nil)
	playLoaded(t, p, 1)

	p.Apply(PlayerFailed{})

	check(t, "status", p.State().Status, StatusStopped)
	wantErr(t, "state", p.State().Err, ErrPlayerUnavailable)
}

func TestTheHighestVolumeCannotBePassed(t *testing.T) {
	p := NewPlayer(80, nil)

	a, err := p.SetVolumeMax(40)
	if err != nil || a.Kind != ActionSetVolume || a.Level != 40 || a.Max != 40 {
		t.Fatalf("SetVolumeMax(40) = %+v, %v, want volume 40", a, err)
	}
	if _, err := p.SetVolume(90); err != nil {
		t.Fatalf("SetVolume(90) error = %v, want nil", err)
	}
	if got := p.State().Volume; got != 40 {
		t.Errorf("volume = %d, want 40", got)
	}
	for _, bad := range []int{0, 101} {
		if _, err := p.SetVolumeMax(bad); !errors.Is(err, ErrInvalidVolumeMax) {
			t.Errorf("SetVolumeMax(%d) = %v, want invalid", bad, err)
		}
	}
}
