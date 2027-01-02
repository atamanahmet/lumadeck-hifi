package app

import (
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

func TestFilePlaybackFollowsReportsForTheCurrentFileOnly(t *testing.T) {
	r := newRig(domain.Disc{}, domain.ErrNoDisc)

	if _, err := r.svc.PlayFiles([]string{"a.flac", "b.flac"}, 0); err != nil {
		t.Fatalf("PlayFiles error = %v, want nil", err)
	}
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Path: "a.flac"})
	r.svc.onAudio(AudioEvent{Kind: AudioEnded, Path: "old.flac"})
	r.svc.onAudio(AudioEvent{Kind: AudioEnded, Path: "a.flac"})
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Path: "b.flac"})
	if _, err := r.svc.Eject(); err != nil {
		t.Fatalf("Eject error = %v, want nil", err)
	}

	wantCalls(t, r.audio, "file a.flac", "file b.flac")
	if st := r.svc.State(); st.Status != domain.StatusPlaying || st.Path != "b.flac" {
		t.Errorf("state = %v %q, want playing b.flac", st.Status, st.Path)
	}
	if r.drive.reads != 0 {
		t.Errorf("disc reads = %d, want 0", r.drive.reads)
	}
}

func TestSeekPublishesTheNewPositionAtOnce(t *testing.T) {
	r := newRig(domain.Disc{}, domain.ErrNoDisc)
	if _, err := r.svc.PlayFiles([]string{"a.flac"}, 0); err != nil {
		t.Fatalf("PlayFiles error = %v, want nil", err)
	}
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Path: "a.flac"})
	sub := r.svc.Subscribe()
	r.svc.SetTopics(sub, TopicPosition)

	if _, err := r.svc.Seek(42 * time.Second); err != nil {
		t.Fatalf("Seek error = %v, want nil", err)
	}

	if u := sub.Take(); u.Position == nil || u.Position.Position != 42*time.Second || u.Position.Path != "a.flac" {
		t.Errorf("position = %+v, want a.flac at 42s", u.Position)
	}
}

func TestRenameKeepsTheQueuePlayingUnderTheNewPath(t *testing.T) {
	r := newRig(domain.Disc{}, domain.ErrNoDisc)
	if _, err := r.svc.PlayFiles([]string{"Old/1.flac", "Old/2.flac"}, 0); err != nil {
		t.Fatalf("PlayFiles error = %v, want nil", err)
	}
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Path: "Old/1.flac"})

	r.svc.Rename("Old", "New")
	r.svc.onAudio(AudioEvent{Kind: AudioEnded, Path: "New/1.flac"})

	wantCalls(t, r.audio, "file Old/1.flac", "renamed New/1.flac", "file New/2.flac")
}
