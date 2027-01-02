// Package e2e tests the command line against the real server and service,
// with fake audio and drive.
package e2e

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/app"
	"github.com/atamanahmet/lumadeck-hifi/internal/cli"
	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
	"github.com/atamanahmet/lumadeck-hifi/internal/server"
)

type audio struct{ events chan app.AudioEvent }

func (audio) PlayTrack(context.Context, int) error      { return nil }
func (audio) PlayFile(context.Context, string) error    { return nil }
func (audio) Pause(context.Context) error               { return nil }
func (audio) Resume(context.Context) error              { return nil }
func (audio) Stop(context.Context) error                { return nil }
func (audio) Seek(context.Context, time.Duration) error { return nil }
func (audio) SetVolume(context.Context, int) error      { return nil }
func (a audio) Events() <-chan app.AudioEvent           { return a.events }

type drive struct {
	disc domain.Disc
	err  error
}

func (d drive) Disc(context.Context) (domain.Disc, error) { return d.disc, d.err }
func (d drive) Eject(context.Context) error               { return nil }

type store struct{}

func (store) Load() (int, int)      { return 60, 100 }
func (store) Save(int, _ int) error { return nil }

func start(t *testing.T, d drive) (socket string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "lm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket = filepath.Join(dir, "p.sock")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := app.New(audio{events: make(chan app.AudioEvent)}, d, store{}, app.Config{}, nil, log)
	ln, err := server.Listen(socket)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { server.New(svc, server.Options{Name: "lumadeckd"}, log).Serve(ctx, ln); close(done) }()
	go svc.Run(ctx)
	t.Cleanup(func() { cancel(); <-done })
	return socket
}

func ctl(socket string, args ...string) (code int, out, errOut string) {
	var o, e bytes.Buffer
	code = cli.Run(append([]string{"-socket", socket}, args...), strings.NewReader(""), &o, &e, func(string) string { return "" })
	return code, o.String(), e.String()
}

func twoTracks() domain.Disc {
	return domain.Disc{ID: "disc-a", Tracks: []domain.Track{
		{Number: 1, Length: 229 * time.Second},
		{Number: 2, Length: 286 * time.Second},
	}}
}

func TestCommandsWorkAgainstTheRealService(t *testing.T) {
	sock := start(t, drive{disc: twoTracks()})

	code, out, errOut := ctl(sock, "status")
	if code != 0 || !strings.Contains(out, "status    stopped") || !strings.Contains(out, "volume    60") {
		t.Fatalf("status: exit %d out %q err %q, want stopped at volume 60", code, out, errOut)
	}

	code, out, _ = ctl(sock, "play", "2")
	if code != 0 || !strings.Contains(out, "status    loading") || !strings.Contains(out, "track     2") {
		t.Errorf("play 2: exit %d out %q, want loading track 2", code, out)
	}

	code, out, _ = ctl(sock, "disc")
	if code != 0 || !strings.Contains(out, "disc      disc-a") || !strings.Contains(out, "  2  04:46  Track 2") {
		t.Errorf("disc: exit %d out %q, want the two tracks", code, out)
	}

	code, out, _ = ctl(sock, "volume", "30")
	if code != 0 || !strings.Contains(out, "volume    30") {
		t.Errorf("volume 30: exit %d out %q", code, out)
	}

	code, out, _ = ctl(sock, "shuffle", "on")
	if code != 0 || !strings.Contains(out, "shuffle   on") {
		t.Errorf("shuffle on: exit %d out %q", code, out)
	}

	code, _, errOut = ctl(sock, "next")
	if code != 1 || !strings.Contains(errOut, "busy") {
		t.Errorf("next while loading: exit %d err %q, want busy", code, errOut)
	}

	code, out, _ = ctl(sock, "stop")
	if code != 0 || !strings.Contains(out, "status    stopped") {
		t.Errorf("stop: exit %d out %q", code, out)
	}
}

func TestErrorsReachTheCommandLine(t *testing.T) {
	sock := start(t, drive{err: domain.ErrNoDisc})

	code, _, errOut := ctl(sock, "play")
	if code != 1 || !strings.Contains(errOut, "no_disc") {
		t.Errorf("play without disc: exit %d err %q, want no_disc", code, errOut)
	}

	code, _, errOut = ctl(sock, "disc")
	if code != 1 || !strings.Contains(errOut, "no_disc") {
		t.Errorf("disc without disc: exit %d err %q, want no_disc", code, errOut)
	}
}

func TestLostDriveIsReportedToTheCommandLine(t *testing.T) {
	sock := start(t, drive{err: domain.ErrDriveLost})

	code, _, errOut := ctl(sock, "play")
	if code != 1 || !strings.Contains(errOut, "drive_lost") {
		t.Errorf("play: exit %d err %q, want drive_lost", code, errOut)
	}
	code, out, _ := ctl(sock, "status")
	if code != 0 || !strings.Contains(out, "drive     lost") {
		t.Errorf("status: exit %d out %q, want drive lost", code, out)
	}
}

func (audio) Renamed(string) {}
