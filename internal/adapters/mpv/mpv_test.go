package mpv

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/app"
	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

type fakeMPV struct {
	ln net.Listener

	mu     sync.Mutex
	conn   net.Conn
	cmds   []string
	silent bool
}

func newFakeMPV(t *testing.T, socket string) *fakeMPV {
	t.Helper()
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	f := &fakeMPV{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.conn = c
			f.mu.Unlock()
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeMPV) serve(c net.Conn) {
	sc := bufio.NewScanner(c)
	for sc.Scan() {
		var m struct {
			Command   []any `json:"command"`
			RequestID int   `json:"request_id"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil || len(m.Command) == 0 {
			continue
		}
		parts := make([]string, len(m.Command))
		for i, p := range m.Command {
			parts[i] = fmt.Sprint(p)
		}
		line := strings.Join(parts, " ")
		f.mu.Lock()
		f.cmds = append(f.cmds, line)
		silent := f.silent
		f.mu.Unlock()
		if silent {
			continue
		}
		if m.RequestID != 0 {
			f.send(fmt.Sprintf(`{"request_id":%d,"error":"success"}`, m.RequestID))
		}
		switch {
		case strings.HasPrefix(line, "loadfile "):
			f.send(`{"event":"file-loaded"}`)
			if line == "loadfile cdda://" {
				f.chapter(0)
			}
		case strings.HasPrefix(line, "set_property chapter "):
			var n int
			fmt.Sscanf(line, "set_property chapter %d", &n)
			f.chapter(n)
		case line == "stop":
			f.send(`{"event":"end-file","reason":"stop"}`)
		}
	}
}

func (f *fakeMPV) send(line string) {
	f.mu.Lock()
	c := f.conn
	f.mu.Unlock()
	if c != nil {
		fmt.Fprintln(c, line)
	}
}

func (f *fakeMPV) chapter(n int) {
	f.send(fmt.Sprintf(`{"event":"property-change","id":1,"name":"chapter","data":%d}`, n))
}

func (f *fakeMPV) timePos(sec float64) {
	f.send(fmt.Sprintf(`{"event":"property-change","id":2,"name":"time-pos","data":%v}`, sec))
}

func (f *fakeMPV) duration(sec float64) {
	f.send(fmt.Sprintf(`{"event":"property-change","id":3,"name":"duration","data":%v}`, sec))
}

func (f *fakeMPV) commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.cmds)
}

func (f *fakeMPV) setSilent(v bool) {
	f.mu.Lock()
	f.silent = v
	f.mu.Unlock()
}

func (f *fakeMPV) hangUp() {
	f.mu.Lock()
	c := f.conn
	f.mu.Unlock()
	if c != nil {
		c.Close()
	}
}

type rig struct {
	t      *testing.T
	socket string
	p      *Player
	mu     sync.Mutex
	fake   *fakeMPV
	clock  time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	dir, err := os.MkdirTemp("", "lm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	r := &rig{t: t, socket: filepath.Join(dir, "m.sock"), clock: time.Unix(1000, 0)}
	r.fake = newFakeMPV(t, r.socket)
	cfg := Config{Socket: r.socket, Volume: 70, ConnectWait: 2 * time.Second}
	r.p = New(cfg, func() time.Time {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.clock
	})
	t.Cleanup(r.p.Close)
	return r
}

func (r *rig) advance(d time.Duration) {
	r.mu.Lock()
	r.clock = r.clock.Add(d)
	r.mu.Unlock()
}

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	t.Cleanup(cancel)
	return c
}

func (r *rig) next() app.AudioEvent {
	r.t.Helper()
	select {
	case e := <-r.p.Events():
		return e
	case <-time.After(2 * time.Second):
		r.t.Fatal("no audio event within 2s")
		return app.AudioEvent{}
	}
}

func (r *rig) wantNoEvent() {
	r.t.Helper()
	select {
	case e := <-r.p.Events():
		r.t.Fatalf("unexpected event %+v", e)
	case <-time.After(150 * time.Millisecond):
	}
}

func (r *rig) wantEvent(kind app.AudioEventKind, track int) {
	r.t.Helper()
	e := r.next()
	if e.Kind != kind || e.Track != track {
		r.t.Fatalf("event = %+v, want kind %v track %d", e, kind, track)
	}
}

func (r *rig) play(track int) {
	r.t.Helper()
	if err := r.p.PlayTrack(ctx(r.t), track); err != nil {
		r.t.Fatalf("PlayTrack(%d) error = %v, want nil", track, err)
	}
}

func (r *rig) wantCommand(want string) {
	r.t.Helper()
	if !slices.Contains(r.fake.commands(), want) {
		r.t.Errorf("commands = %v, want %q among them", r.fake.commands(), want)
	}
}

func (r *rig) wantNoCommand(prefix string) {
	r.t.Helper()
	for _, c := range r.fake.commands() {
		if strings.HasPrefix(c, prefix) {
			r.t.Errorf("command %q was sent, want none starting with %q", c, prefix)
		}
	}
}

func TestPlayTrackLoadsTheDiscAndJumpsToTheChapter(t *testing.T) {
	r := newRig(t)

	r.play(3)

	r.wantEvent(app.AudioStarted, 3)
	r.wantCommand("loadfile cdda://")
	r.wantCommand("set_property chapter 2")
}

func TestFirstTrackNeedsNoChapterJump(t *testing.T) {
	r := newRig(t)

	r.play(1)

	r.wantEvent(app.AudioStarted, 1)
	r.wantNoCommand("set_property chapter")
}

func TestMpvIsRunWithTheConfiguredDeviceAndLimits(t *testing.T) {
	cfg := Config{
		Socket:      "/run/m.sock",
		CDDADevice:  "/dev/disk/by-id/usb-TEST-0:0",
		AudioDevice: "alsa/test",
		CacheBytes:  20 << 20,
		Volume:      70,
	}

	args := Args(cfg)

	for _, want := range []string{
		"--cdda-device=/dev/disk/by-id/usb-TEST-0:0",
		"--audio-device=alsa/test",
		"--demuxer-max-bytes=20971520",
		"--volume=49.77",
		"--volume-max=100",
		"--audio-format=float",
		"--idle=yes",
		"--input-ipc-server=/run/m.sock",
	} {
		if !slices.Contains(args, want) {
			t.Errorf("args = %v, missing %s", args, want)
		}
	}
	for _, a := range args {
		if strings.Contains(a, "/dev/sr") {
			t.Errorf("arg %q holds a hardcoded drive path", a)
		}
	}
}

func TestJumpWhileLoadedOnlyChangesTheChapter(t *testing.T) {
	r := newRig(t)
	r.play(1)
	r.wantEvent(app.AudioStarted, 1)

	r.play(2)

	r.wantEvent(app.AudioStarted, 2)
	loads := 0
	for _, c := range r.fake.commands() {
		if c == "loadfile cdda://" {
			loads++
		}
	}
	if loads != 1 {
		t.Errorf("loadfile sent %d times, want 1", loads)
	}
}

func TestPlayingTheSameTrackAgainReportsStartedAgain(t *testing.T) {
	r := newRig(t)
	r.play(2)
	r.wantEvent(app.AudioStarted, 2)

	r.play(2)

	r.wantEvent(app.AudioStarted, 2)
}

func TestLengthOfAFileIsReportedWithItsPath(t *testing.T) {
	r := newRig(t)
	if err := r.p.PlayFile(ctx(t), "a.mp3"); err != nil {
		t.Fatalf("PlayFile error = %v, want nil", err)
	}

	r.fake.duration(90.5)

	for {
		if e := r.next(); e.Kind == app.AudioLength {
			if e.Path != "a.mp3" || e.Length != 90500*time.Millisecond {
				t.Errorf("event = %+v, want a.mp3 of 1m30.5s", e)
			}
			return
		}
	}
}

func TestChapterChangeByMpvIsReportedAsTrackChange(t *testing.T) {
	r := newRig(t)
	r.play(1)
	r.wantEvent(app.AudioStarted, 1)

	r.fake.chapter(1)

	r.wantEvent(app.AudioTrackChanged, 2)
}

func TestEndOfFileAndErrorAreReportedAndStopIsNot(t *testing.T) {
	r := newRig(t)
	r.play(1)
	r.wantEvent(app.AudioStarted, 1)
	if err := r.p.Stop(ctx(t)); err != nil {
		t.Fatalf("Stop error = %v, want nil", err)
	}
	r.wantNoEvent()

	r.fake.send(`{"event":"end-file","reason":"eof"}`)
	r.wantEvent(app.AudioEnded, 0)
	r.fake.send(`{"event":"end-file","reason":"error"}`)
	r.wantEvent(app.AudioFailed, 0)
}

func TestPositionIsReportedOncePerSecond(t *testing.T) {
	r := newRig(t)
	r.play(1)
	r.wantEvent(app.AudioStarted, 1)

	r.fake.timePos(1.0)
	first := r.next()
	r.fake.timePos(1.4)
	r.wantNoEvent()
	r.advance(time.Second)
	r.fake.timePos(2.5)
	second := r.next()

	if first.Kind != app.AudioPosition || first.Position != time.Second {
		t.Errorf("first = %+v, want position 1s", first)
	}
	if second.Kind != app.AudioPosition || second.Position != 2500*time.Millisecond {
		t.Errorf("second = %+v, want position 2.5s", second)
	}
}

func TestLostConnectionIsReportedAndTheNextPlayConnectsAgain(t *testing.T) {
	r := newRig(t)
	r.play(1)
	r.wantEvent(app.AudioStarted, 1)

	r.fake.hangUp()
	r.wantEvent(app.AudioDied, 0)
	r.play(2)

	r.wantEvent(app.AudioStarted, 2)
}

func TestSilentMpvTimesOut(t *testing.T) {
	r := newRig(t)
	r.play(1)
	r.wantEvent(app.AudioStarted, 1)
	r.fake.setSilent(true)
	c, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	err := r.p.Pause(c)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Pause error = %v, want deadline exceeded", err)
	}
}

func TestNoMpvReportsPlayerUnavailable(t *testing.T) {
	r := newRig(t)
	r.p.cfg.Socket = r.socket + ".none"
	r.p.cfg.ConnectWait = 100 * time.Millisecond

	err := r.p.PlayTrack(ctx(t), 1)

	if !errors.Is(err, domain.ErrPlayerUnavailable) {
		t.Errorf("PlayTrack error = %v, want player unavailable", err)
	}
}

func TestControlCallsDoNotConnect(t *testing.T) {
	r := newRig(t)

	for _, err := range []error{
		r.p.Pause(ctx(t)),
		r.p.Resume(ctx(t)),
		r.p.Stop(ctx(t)),
		r.p.SetVolume(ctx(t), 40),
	} {
		if err != nil {
			t.Errorf("call error = %v, want nil", err)
		}
	}

	if got := r.fake.commands(); len(got) != 0 {
		t.Errorf("commands = %v, want none", got)
	}
}

func TestLowVolumeLevelsStayAudible(t *testing.T) {
	for level, want := range map[int]float64{0: 0, 1: 10, 50: 31.3, 100: 100} {
		if got := softVolume(level, domain.DefaultVolumeRange); math.Abs(got-want) > 0.05 {
			t.Errorf("softVolume(%d) = %v, want %v", level, got, want)
		}
	}
}

func TestTheLowestRangeStillPlaysAboveZero(t *testing.T) {
	low := domain.VolumeRange{MinDB: -750, MaxDB: 0}
	if first, second := softVolume(1, low), softVolume(2, low); first <= 0 || second <= first {
		t.Errorf("softVolume at -750 = %v, %v, want rising values above 0", first, second)
	}
}

func TestANewRangeChangesTheVolumeOfARunningMpv(t *testing.T) {
	r := newRig(t)
	r.play(1)
	r.wantEvent(app.AudioStarted, 1)
	r.p.SetVolume(ctx(t), 100)

	r.p.SetRange(ctx(t), domain.VolumeRange{MinDB: -60, MaxDB: -30})

	r.wantCommand("set_property volume 31.62")
}

func TestVolumeSetBeforeConnectingIsSentOnConnect(t *testing.T) {
	r := newRig(t)
	r.p.SetVolume(ctx(t), 40)

	r.play(1)

	r.wantCommand("set_property volume 24.77")
}

func TestVolumeIsSentToARunningMpv(t *testing.T) {
	r := newRig(t)
	r.play(1)
	r.wantEvent(app.AudioStarted, 1)

	r.p.SetVolume(ctx(t), 55)

	r.wantCommand("set_property volume 35.11")
}

func TestCloseStopsWhatPlays(t *testing.T) {
	r := newRig(t)
	r.play(1)
	r.wantEvent(app.AudioStarted, 1)
	before := len(r.fake.commands())

	r.p.Close()

	deadline := time.After(2 * time.Second)
	for !slices.Contains(r.fake.commands()[before:], "stop") {
		select {
		case <-deadline:
			t.Fatalf("commands after Close = %v, want stop", r.fake.commands()[before:])
		case <-time.After(10 * time.Millisecond):
		}
	}
	r.wantNoEvent()
}

func TestPrepareKeepsARegularFileAtTheSocketPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.sock")
	os.WriteFile(path, []byte("keep me"), 0o600)

	_, _, err := Prepare(Config{Socket: path})

	if err == nil {
		t.Error("Prepare error = nil, want an error")
	}
	if got, _ := os.ReadFile(path); string(got) != "keep me" {
		t.Errorf("file at the socket path = %q, want it untouched", got)
	}
}

func TestPrepareCreatesTheSocketFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = Prepare(Config{Binary: exe, Socket: filepath.Join(dir, "m.sock")})

	if err != nil {
		t.Fatalf("Prepare error = %v, want nil", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("socket folder: %v, want it created", err)
	}
}
