package app

import (
	"testing"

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
