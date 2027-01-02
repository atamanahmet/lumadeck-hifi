package server

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/app"
	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

var _ Backend = (*app.Service)(nil)

type fakeAudio struct{ events chan app.AudioEvent }

func (f *fakeAudio) PlayTrack(context.Context, int) error      { return nil }
func (f *fakeAudio) PlayFile(context.Context, string) error    { return nil }
func (f *fakeAudio) Pause(context.Context) error               { return nil }
func (f *fakeAudio) Resume(context.Context) error              { return nil }
func (f *fakeAudio) Stop(context.Context) error                { return nil }
func (f *fakeAudio) Seek(context.Context, time.Duration) error { return nil }
func (f *fakeAudio) SetVolume(context.Context, int) error      { return nil }
func (f *fakeAudio) Events() <-chan app.AudioEvent             { return f.events }

type fakeDrive struct {
	mu   sync.Mutex
	disc domain.Disc
	err  error
}

func (f *fakeDrive) Disc(context.Context) (domain.Disc, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.disc, f.err
}
func (f *fakeDrive) Eject(context.Context) error { return nil }

type memStore struct{}

func (memStore) Load() (int, int)      { return 80, 100 }
func (memStore) Save(int, _ int) error { return nil }

type env struct {
	t     *testing.T
	svc   *app.Service
	audio *fakeAudio
	drive *fakeDrive
	sock  string
	stop  func()
}

func (e *env) waitStatus(want domain.Status) {
	e.t.Helper()
	for range 100 {
		if e.svc.State().Status == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Fatalf("status = %v, want %v", e.svc.State().Status, want)
}

func newEnv(t *testing.T, opt Options) *env {
	t.Helper()
	return newEnvWith(t, opt)
}

func newEnvWith(t *testing.T, opt Options, appOpts ...app.Option) *env {
	t.Helper()
	dir, err := os.MkdirTemp("", "lm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	e := &env{t: t, audio: &fakeAudio{events: make(chan app.AudioEvent, 8)}, drive: &fakeDrive{}, sock: filepath.Join(dir, "p.sock")}
	e.drive.disc = domain.Disc{ID: "d1", Tracks: []domain.Track{
		{Number: 1, Length: 100 * time.Second},
		{Number: 2, Length: 200 * time.Second},
	}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	e.svc = app.New(e.audio, e.drive, memStore{}, app.Config{}, func(int) int { return 0 }, logger, appOpts...)
	ln, err := Listen(e.sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(e.svc, opt, logger)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { srv.Serve(ctx, ln); close(done) }()
	go e.svc.Run(ctx)
	var once sync.Once
	e.stop = func() { once.Do(func() { cancel(); <-done }) }
	t.Cleanup(e.stop)
	return e
}

type client struct {
	t  *testing.T
	c  net.Conn
	sc *bufio.Scanner
}

func (e *env) dial() *client {
	e.t.Helper()
	c, err := net.Dial("unix", e.sock)
	if err != nil {
		e.t.Fatalf("dial: %v", err)
	}
	e.t.Cleanup(func() { c.Close() })
	return &client{t: e.t, c: c, sc: bufio.NewScanner(c)}
}

func (c *client) send(line string) {
	c.t.Helper()
	if _, err := io.WriteString(c.c, line+"\n"); err != nil {
		c.t.Fatalf("send: %v", err)
	}
}

func (c *client) recv() map[string]any {
	c.t.Helper()
	c.c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if !c.sc.Scan() {
		c.t.Fatalf("no line received: %v", c.sc.Err())
	}
	var m map[string]any
	if err := json.Unmarshal(c.sc.Bytes(), &m); err != nil {
		c.t.Fatalf("bad line %q: %v", c.sc.Text(), err)
	}
	return m
}

func (c *client) wantClosed() {
	c.t.Helper()
	c.c.SetReadDeadline(time.Now().Add(2 * time.Second))
	for c.sc.Scan() {
	}
	if err := c.sc.Err(); err != nil && !strings.Contains(err.Error(), "closed") && !strings.Contains(err.Error(), "reset") {
		c.t.Fatalf("connection not closed cleanly: %v", err)
	}
}

func (c *client) call(line string) map[string]any {
	c.t.Helper()
	c.send(line)
	return c.recv()
}

func errCode(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func result(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	if m["ok"] != true {
		t.Fatalf("reply = %v, want ok", m)
	}
	r, _ := m["result"].(map[string]any)
	return r
}

func TestHelloNamesTheServerAndVersions(t *testing.T) {
	c := newEnv(t, Options{Name: "lumadeckd", Version: "9.9"}).dial()

	r := result(t, c.call(`{"v":1,"id":"1","cmd":"hello","args":{"client":{"name":"t","version":"1"}}}`))

	server := r["server"].(map[string]any)
	if server["name"] != "lumadeckd" || server["version"] != "9.9" {
		t.Errorf("server = %v, want lumadeckd 9.9", server)
	}
	if v := r["versions"].([]any); len(v) != 1 || v[0] != float64(1) {
		t.Errorf("versions = %v, want [1]", v)
	}
}

func TestSubscribeRepliesFirstThenSendsStateAndDisc(t *testing.T) {
	e := newEnv(t, Options{})
	e.svc.Play(0)
	c := e.dial()

	reply := c.call(`{"v":1,"id":"1","cmd":"subscribe"}`)
	first := c.recv()
	second := c.recv()

	if reply["id"] != "1" || reply["ok"] != true {
		t.Errorf("first line = %v, want the reply to subscribe", reply)
	}
	if first["event"] != "state" || second["event"] != "disc" {
		t.Errorf("events = %v then %v, want state then disc", first["event"], second["event"])
	}
	data := first["data"].(map[string]any)
	if data["status"] != "loading" || data["disc_id"] != "d1" || data["track"] != float64(1) {
		t.Errorf("state = %v, want loading track 1 of d1", data)
	}
}

func TestSubscribedClientsGetStateChangesAndPositions(t *testing.T) {
	e := newEnv(t, Options{})
	a, b := e.dial(), e.dial()
	for _, c := range []*client{a, b} {
		c.call(`{"v":1,"id":"1","cmd":"subscribe"}`)
		c.recv()
		c.recv()
	}

	e.svc.Play(2)
	e.audio.events <- app.AudioEvent{Kind: app.AudioStarted, Track: 2}
	e.waitStatus(domain.StatusPlaying)
	e.audio.events <- app.AudioEvent{Kind: app.AudioPosition, Position: 130 * time.Second}

	for i, c := range []*client{a, b} {
		sawPlaying, sawPosition := false, false
		for range 8 {
			m := c.recv()
			d, _ := m["data"].(map[string]any)
			if m["event"] == "state" && d["status"] == "playing" {
				sawPlaying = true
			}
			if m["event"] == "position" && d["track"] == float64(2) && d["position_ms"] == float64(30000) {
				sawPosition = true
			}
			if sawPlaying && sawPosition {
				break
			}
		}
		if !sawPlaying || !sawPosition {
			t.Errorf("client %d: playing state %v, position %v, want both", i, sawPlaying, sawPosition)
		}
	}
}

func TestSubscribeTopicsFilterEvents(t *testing.T) {
	e := newEnv(t, Options{})
	e.svc.Play(0)
	c := e.dial()
	c.call(`{"v":1,"id":"1","cmd":"subscribe","args":{"topics":["disc"]}}`)
	if m := c.recv(); m["event"] != "disc" {
		t.Fatalf("first event = %v, want disc", m["event"])
	}

	e.svc.Stop()
	reply := c.call(`{"v":1,"id":"2","cmd":"player.state"}`)

	if reply["id"] != "2" {
		t.Errorf("next line = %v, want the reply to player.state, not a state event", reply)
	}
}

func TestUnknownTopicIsIgnored(t *testing.T) {
	c := newEnv(t, Options{}).dial()

	reply := c.call(`{"v":1,"id":"1","cmd":"subscribe","args":{"topics":["volume","disc"]}}`)

	if reply["ok"] != true {
		t.Fatalf("reply = %v, want ok", reply)
	}
	if m := c.recv(); m["event"] != "disc" {
		t.Errorf("first event = %v, want disc", m["event"])
	}
}

func TestPlayAndTheOtherCommandsReturnTheState(t *testing.T) {
	c := newEnv(t, Options{}).dial()

	play := result(t, c.call(`{"v":1,"id":"1","cmd":"player.play","args":{"track":2}}`))
	vol := result(t, c.call(`{"v":1,"id":"2","cmd":"player.volume","args":{"level":33}}`))
	shuf := result(t, c.call(`{"v":1,"id":"3","cmd":"player.shuffle","args":{"enabled":true}}`))

	if play["status"] != "loading" || play["track"] != float64(2) {
		t.Errorf("play result = %v, want loading track 2", play)
	}
	if vol["volume"] != float64(33) {
		t.Errorf("volume result = %v, want 33", vol)
	}
	if shuf["shuffle"] != true {
		t.Errorf("shuffle result = %v, want true", shuf)
	}
}

func TestErrorsGetTheirStableCodes(t *testing.T) {
	e := newEnv(t, Options{})
	c := e.dial()

	cases := []struct{ line, code string }{
		{`{"v":1,"id":"1","cmd":"player.play","args":{"track":9}}`, "no_such_track"},
		{`{"v":1,"id":"2","cmd":"player.play","args":{"track":0}}`, "invalid_args"},
		{`{"v":1,"id":"3","cmd":"player.play","args":{"track":"x"}}`, "invalid_args"},
		{`{"v":1,"id":"4","cmd":"player.volume","args":{"level":101}}`, "invalid_args"},
		{`{"v":1,"id":"5","cmd":"player.volume"}`, "invalid_args"},
		{`{"v":1,"id":"6","cmd":"player.shuffle"}`, "invalid_args"},
		{`{"v":1,"id":"7","cmd":"nope"}`, "unknown_command"},
		{`{"v":1,"id":"8","cmd":"disc.cover"}`, "no_cover"},
		{`{"v":1,"id":"9","cmd":"disc.select","args":{"release":"x"}}`, "invalid_args"},
	}
	e.svc.Play(0)
	e.audio.events <- app.AudioEvent{Kind: app.AudioStarted, Track: 1}
	e.waitStatus(domain.StatusPlaying)
	for _, tc := range cases {
		if got := errCode(c.call(tc.line)); got != tc.code {
			t.Errorf("%s -> %q, want %q", tc.line, got, tc.code)
		}
	}
}

func TestNoDiscGivesNoDiscErrors(t *testing.T) {
	e := newEnv(t, Options{})
	e.drive.mu.Lock()
	e.drive.err = domain.ErrNoDisc
	e.drive.mu.Unlock()
	c := e.dial()

	for _, cmd := range []string{"player.play", "disc.get", "disc.cover", "disc.select"} {
		reply := c.call(`{"v":1,"id":"1","cmd":"` + cmd + `"}`)
		if errCode(reply) != "no_disc" {
			t.Errorf("%s reply = %v, want no_disc", cmd, reply)
		}
	}
}

func TestDiscGetListsTracksWithDefaultTitles(t *testing.T) {
	e := newEnv(t, Options{})
	e.svc.Play(0)
	c := e.dial()

	d := result(t, c.call(`{"v":1,"id":"1","cmd":"disc.get"}`))

	tracks := d["tracks"].([]any)
	second := tracks[1].(map[string]any)
	if d["disc_id"] != "d1" || len(tracks) != 2 || second["title"] != "Track 2" || second["length_ms"] != float64(200000) {
		t.Errorf("disc = %v, want d1 with Track 2 of 200000 ms", d)
	}
	if d["metadata"] != "none" || d["album"] != nil || d["has_cover"] != false {
		t.Errorf("disc = %v, want no metadata", d)
	}
}

func TestBadLinesGetBadRequestAndTheConnectionStaysOpen(t *testing.T) {
	c := newEnv(t, Options{}).dial()

	bad := c.call(`not json`)
	versioned := c.call(`{"v":2,"id":"5","cmd":"player.state"}`)
	good := c.call(`{"v":1,"id":"6","cmd":"player.state"}`)

	if errCode(bad) != "bad_request" || bad["id"] != nil {
		t.Errorf("bad = %v, want bad_request with null id", bad)
	}
	if errCode(versioned) != "unsupported_version" || versioned["id"] != "5" {
		t.Errorf("versioned = %v, want unsupported_version for id 5", versioned)
	}
	if good["ok"] != true {
		t.Errorf("good = %v, want ok", good)
	}
}

func TestTooLongLineGetsBadRequestAndTheConnectionCloses(t *testing.T) {
	c := newEnv(t, Options{MaxLine: 1024}).dial()

	c.send(`{"v":1,"id":"1","cmd":"` + strings.Repeat("x", 2000) + `"}`)
	reply := c.recv()

	if errCode(reply) != "bad_request" {
		t.Errorf("reply = %v, want bad_request", reply)
	}
	c.wantClosed()
}

func TestTooManyConnectionsAreRefused(t *testing.T) {
	e := newEnv(t, Options{MaxConnections: 1})
	first := e.dial()
	first.call(`{"v":1,"id":"1","cmd":"player.state"}`)

	second := e.dial()

	second.wantClosed()
	if r := first.call(`{"v":1,"id":"2","cmd":"player.state"}`); r["ok"] != true {
		t.Errorf("first client reply = %v, want ok", r)
	}
}

func TestSlotIsFreedWhenAClientLeaves(t *testing.T) {
	e := newEnv(t, Options{MaxConnections: 1})
	first := e.dial()
	first.call(`{"v":1,"id":"1","cmd":"player.state"}`)
	first.c.Close()
	time.Sleep(100 * time.Millisecond)

	second := e.dial()

	if r := second.call(`{"v":1,"id":"1","cmd":"player.state"}`); r["ok"] != true {
		t.Errorf("reply = %v, want ok", r)
	}
}

func TestListenReplacesAStaleSocketButNotALiveOne(t *testing.T) {
	dir, _ := os.MkdirTemp("", "lm")
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "sub", "p.sock")

	ln, err := Listen(path)
	if err != nil {
		t.Fatalf("first Listen error = %v", err)
	}
	if _, err := Listen(path); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("second Listen error = %v, want already listening", err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()

	ln2, err := Listen(path)
	if err != nil {
		t.Fatalf("Listen over a stale socket error = %v, want nil", err)
	}
	ln2.Close()
}

func TestShutdownClosesClients(t *testing.T) {
	e := newEnv(t, Options{})
	c := e.dial()
	c.call(`{"v":1,"id":"1","cmd":"player.state"}`)

	e.stop()

	c.wantClosed()
}

type fakeSource struct{}

func (fakeSource) Lookup(context.Context, domain.Disc) ([]domain.Release, error) {
	return []domain.Release{
		{ID: "r1", Title: "First", Artist: "Band", Year: 1999, Tracks: []domain.ReleaseTrack{{Title: "One", Artist: "Band"}, {Title: "Two"}}},
		{ID: "r2", Title: "Second", Artist: "Other"},
	}, nil
}

func (fakeSource) Cover(_ context.Context, release string) ([]byte, error) {
	if release == "r1" {
		return []byte("\x89PNG\r\n\x1a\n0000"), nil
	}
	return nil, domain.ErrNoCover
}

type fakeCache struct {
	mu       sync.Mutex
	releases []domain.Release
	selected string
}

func (f *fakeCache) Load(string) ([]domain.Release, string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.releases, f.selected, f.releases != nil
}

func (f *fakeCache) Save(_ string, r []domain.Release, sel string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releases, f.selected = r, sel
	return nil
}

func (f *fakeCache) LoadCover(string) ([]byte, bool) { return nil, false }
func (f *fakeCache) SaveCover(string, []byte) error  { return nil }

func (e *env) waitDisc(c *client, ok func(map[string]any) bool) map[string]any {
	e.t.Helper()
	for range 200 {
		d := result(e.t, c.call(`{"v":1,"id":"w","cmd":"disc.get"}`))
		if ok(d) {
			return d
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Fatal("disc never reached the wanted state")
	return nil
}

func TestDiscShowsNamesCandidatesAndCoverFromMetadata(t *testing.T) {
	e := newEnvWith(t, Options{}, app.WithMetadata(fakeSource{}, &fakeCache{}))
	e.svc.Play(0)
	c := e.dial()

	d := e.waitDisc(c, func(d map[string]any) bool { return d["has_cover"] == true })
	cover := result(t, c.call(`{"v":1,"id":"2","cmd":"disc.cover"}`))

	album := d["album"].(map[string]any)
	first := d["tracks"].([]any)[0].(map[string]any)
	if d["metadata"] != "found" || album["release"] != "r1" || album["title"] != "First" || album["year"] != float64(1999) {
		t.Errorf("disc = %v, want found with release r1", d)
	}
	if first["title"] != "One" || first["artist"] != "Band" {
		t.Errorf("track 1 = %v, want One by Band", first)
	}
	if len(d["candidates"].([]any)) != 2 {
		t.Errorf("candidates = %v, want 2", d["candidates"])
	}
	if cover["mime"] != "image/png" || cover["data"] == "" {
		t.Errorf("cover = %v, want a png as base64", cover)
	}
}

func TestSelectChangesTheReleaseAndRefusesUnknownOnes(t *testing.T) {
	e := newEnvWith(t, Options{}, app.WithMetadata(fakeSource{}, &fakeCache{}))
	e.svc.Play(0)
	c := e.dial()
	e.waitDisc(c, func(d map[string]any) bool { return d["has_cover"] == true })

	picked := result(t, c.call(`{"v":1,"id":"1","cmd":"disc.select","args":{"release":"r2"}}`))
	unknown := c.call(`{"v":1,"id":"2","cmd":"disc.select","args":{"release":"zzz"}}`)
	missing := c.call(`{"v":1,"id":"3","cmd":"disc.select","args":{}}`)

	if picked["album"].(map[string]any)["release"] != "r2" || picked["has_cover"] != false {
		t.Errorf("disc = %v, want release r2 and no cover yet", picked)
	}
	if errCode(unknown) != "invalid_args" || errCode(missing) != "invalid_args" {
		t.Errorf("codes = %q, %q, want invalid_args twice", errCode(unknown), errCode(missing))
	}
	e.waitDisc(c, func(d map[string]any) bool { return d["album"].(map[string]any)["release"] == "r2" })
	if code := errCode(c.call(`{"v":1,"id":"4","cmd":"disc.cover"}`)); code != "no_cover" {
		t.Errorf("cover code = %q, want no_cover", code)
	}
}

func TestCoverAndSelectNeedADisc(t *testing.T) {
	e := newEnvWith(t, Options{}, app.WithMetadata(fakeSource{}, &fakeCache{}))
	e.drive.mu.Lock()
	e.drive.err = domain.ErrNoDisc
	e.drive.mu.Unlock()
	c := e.dial()

	cover := errCode(c.call(`{"v":1,"id":"1","cmd":"disc.cover"}`))
	sel := errCode(c.call(`{"v":1,"id":"2","cmd":"disc.select","args":{"release":"r1"}}`))

	if cover != "no_disc" || sel != "no_disc" {
		t.Errorf("codes = %q, %q, want no_disc twice", cover, sel)
	}
}

func TestListenKeepsARegularFileAtTheSocketPath(t *testing.T) {
	dir, _ := os.MkdirTemp("", "lm")
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "p.sock")
	os.WriteFile(path, []byte("keep me"), 0o600)

	_, err := Listen(path)

	if err == nil {
		t.Error("Listen error = nil, want an error")
	}
	if got, _ := os.ReadFile(path); string(got) != "keep me" {
		t.Errorf("file at the socket path = %q, want it untouched", got)
	}
}

func (fakeAudio) Renamed(string) {}
