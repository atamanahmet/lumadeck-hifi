package domain

import (
	"errors"
	"testing"
	"time"
)

func playing(t *testing.T, p *Player, paths []string, index int) {
	t.Helper()
	if _, err := p.PlayFiles(paths, index); err != nil {
		t.Fatalf("PlayFiles(%v, %d) error = %v, want nil", paths, index, err)
	}
	p.Apply(TrackLoaded{})
}

var three = []string{"a/1.flac", "a/2.flac", "b/3.flac"}

func TestFilesPlayWithoutADiscAndStopAfterTheLast(t *testing.T) {
	p := NewPlayer(80, nil)
	playing(t, p, three, 1)
	check(t, "path", p.State().Path, "a/2.flac")
	check(t, "track", p.State().Track, 0)

	a := p.Apply(PlaybackEnded{})
	check(t, "action", a, Action{Kind: ActionPlayFile, Path: "b/3.flac"})
	p.Apply(TrackLoaded{})

	a = p.Apply(PlaybackEnded{})
	check(t, "action after last", a, Action{})
	check(t, "status", p.State().Status, StatusStopped)
	check(t, "path", p.State().Path, "")
}

func TestFilesIgnoreDiscAndDriveEvents(t *testing.T) {
	p := newReady(3, nil)
	playing(t, p, three, 0)

	a := p.Apply(DiscChanged{Disc: &Disc{ID: "other"}})
	check(t, "disc change action", a, Action{})
	a = p.Apply(DriveStateChanged{State: DriveLost})
	check(t, "drive lost action", a, Action{})
	p.Apply(DiscChanged{})
	a, err := p.Eject()
	if err != nil {
		t.Fatalf("Eject() error = %v, want nil", err)
	}

	check(t, "eject action", a, Action{Kind: ActionEject})
	check(t, "status", p.State().Status, StatusPlaying)
	check(t, "path", p.State().Path, "a/1.flac")
}

func TestPlayingADiscTrackEndsFilesOnlyWhenItCanStart(t *testing.T) {
	p := newReady(3, nil)
	playing(t, p, three, 0)

	_, err := p.Play(9)
	wantErr(t, "Play(9)", err, ErrNoSuchTrack)
	check(t, "path after refused", p.State().Path, "a/1.flac")

	a, _ := p.Play(2)
	check(t, "action", a, Action{Kind: ActionPlayTrack, Track: 2})
	check(t, "path", p.State().Path, "")
}

func TestFileThatCannotPlayStopsWithAnError(t *testing.T) {
	p := NewPlayer(80, nil)
	p.PlayFiles(three, 0)

	p.Apply(FileFailed{})

	check(t, "status", p.State().Status, StatusStopped)
	wantErr(t, "state", p.State().Err, ErrNoSuchFile)
}

func TestForgetDropsDeletedFilesFromTheQueue(t *testing.T) {
	p := NewPlayer(80, nil)
	playing(t, p, three, 2)

	a := p.Forget([]string{"a/1.flac"})
	check(t, "action", a, Action{})
	check(t, "path", p.State().Path, "b/3.flac")
	a, _ = p.Prev()
	check(t, "prev", a, Action{Kind: ActionPlayFile, Path: "a/2.flac"})
	p.Apply(TrackLoaded{})

	a = p.Forget([]string{"a"})
	check(t, "action for the current folder", a, Action{Kind: ActionStop})
	check(t, "status", p.State().Status, StatusStopped)
}

func TestSeekMovesOnlyAFile(t *testing.T) {
	p := NewPlayer(50, nil)
	if _, err := p.Seek(time.Second); !errors.Is(err, ErrNotSeekable) {
		t.Fatalf("Seek while stopped error = %v, want ErrNotSeekable", err)
	}
	p.PlayFiles([]string{"a.flac"}, 0)
	if _, err := p.Seek(time.Second); !errors.Is(err, ErrBusy) {
		t.Fatalf("Seek while loading error = %v, want ErrBusy", err)
	}
	p.Apply(TrackLoaded{})
	a, err := p.Seek(42 * time.Second)
	if err != nil || a.Kind != ActionSeek || a.Position != 42*time.Second || p.State().Position != 42*time.Second {
		t.Fatalf("Seek = %+v, %v, state %v, want a seek to 42s", a, err, p.State().Position)
	}
}
