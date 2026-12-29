package mpv

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/app"
)

func (r *rig) playFile(path string) {
	r.t.Helper()
	if err := r.p.PlayFile(ctx(r.t), path); err != nil {
		r.t.Fatalf("PlayFile(%s) error = %v, want nil", path, err)
	}
}

func (r *rig) wantFileEvent(kind app.AudioEventKind, path string) {
	r.t.Helper()
	if e := r.next(); e.Kind != kind || e.Path != path {
		r.t.Fatalf("event = %+v, want kind %v path %q", e, kind, path)
	}
}

func TestPlayFileReportsOnlyTheFileThatIsLoaded(t *testing.T) {
	r := newRig(t)
	r.p.cfg.MusicDir = "music"

	r.playFile("Album/1.flac")
	r.wantFileEvent(app.AudioStarted, "Album/1.flac")
	r.wantCommand("loadfile " + filepath.Join("music", "Album", "1.flac"))
	r.fake.chapter(2)
	r.fake.send(`{"event":"end-file","reason":"eof"}`)
	r.wantFileEvent(app.AudioEnded, "Album/1.flac")

	r.fake.send(`{"event":"end-file","reason":"eof"}`)
	r.wantNoEvent()
	r.fake.send(`{"event":"end-file","reason":"error"}`)
	r.wantFileEvent(app.AudioFailed, "Album/1.flac")
}

func TestPlayTrackAfterAFileLoadsTheDiscAndKeepsItsTrack(t *testing.T) {
	r := newRig(t)
	r.playFile("a.flac")
	r.wantFileEvent(app.AudioStarted, "a.flac")

	r.play(3)
	r.fake.send(`{"event":"end-file","reason":"stop"}`)

	r.wantEvent(app.AudioStarted, 3)
	r.wantCommand("loadfile cdda://")
}

func TestSeekAsksForTheAbsolutePosition(t *testing.T) {
	r := newRig(t)
	r.playFile("a.flac")
	r.wantFileEvent(app.AudioStarted, "a.flac")

	if err := r.p.Seek(ctx(t), 42*time.Second); err != nil {
		t.Fatalf("Seek error = %v, want nil", err)
	}

	r.wantCommand("seek 42 absolute")
}

func TestSeekHoldsBackTheOldPosition(t *testing.T) {
	r := newRig(t)
	r.playFile("a.flac")
	r.wantFileEvent(app.AudioStarted, "a.flac")
	if err := r.p.Seek(ctx(t), 42*time.Second); err != nil {
		t.Fatalf("Seek error = %v, want nil", err)
	}

	r.fake.timePos(3)
	r.wantNoEvent()
	r.advance(time.Second)
	r.fake.timePos(43)

	if e := r.next(); e.Kind != app.AudioPosition || e.Position != 43*time.Second {
		t.Errorf("event = %+v, want position 43s", e)
	}
}
