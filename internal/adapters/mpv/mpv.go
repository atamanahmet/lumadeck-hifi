// Package mpv plays CD tracks and music files through an mpv process that this package starts
// and talks to over mpv's JSON IPC socket.
package mpv

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/app"
	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
	"github.com/atamanahmet/lumadeck-hifi/internal/sockfile"
)

const (
	observeChapter = 1
	observeTimePos = 2
	maxLine        = 1 << 20
)

// Config says how to run mpv.
type Config struct {
	Binary      string
	Socket      string
	CDDADevice  string
	MusicDir    string
	AudioDevice string
	CacheBytes  int64
	Volume      int
	ConnectWait time.Duration
}

// Process is a running mpv process.
type Process interface {
	Wait() error
	Kill() error
}

// Starter starts mpv with the given arguments.
type Starter func(args []string) (Process, error)

// Player implements app.Audio on top of mpv.
type Player struct {
	cfg    Config
	start  Starter
	now    func() time.Time
	events chan app.AudioEvent

	startMu sync.Mutex
	wmu     sync.Mutex

	mu      sync.Mutex
	conn    net.Conn
	proc    Process
	nextID  int
	pending map[int]chan reply
	loaded  bool
	target  int
	chapter int
	emitted int
	volume  int
	lastPos time.Time
	// file is the music file asked for, empty for the disc.
	file string
}

type reply struct {
	err string
}

type message struct {
	Event     string          `json:"event"`
	RequestID int             `json:"request_id"`
	Error     string          `json:"error"`
	Name      string          `json:"name"`
	Data      json.RawMessage `json:"data"`
	Reason    string          `json:"reason"`
}

// New returns a player. A nil start runs the real mpv binary. A nil now uses the clock.
func New(cfg Config, start Starter, now func() time.Time) *Player {
	if cfg.Binary == "" {
		cfg.Binary = "mpv"
	}
	if cfg.ConnectWait <= 0 {
		cfg.ConnectWait = 10 * time.Second
	}
	if start == nil {
		start = execStarter(cfg.Binary)
	}
	if now == nil {
		now = time.Now
	}
	return &Player{
		cfg:     cfg,
		start:   start,
		now:     now,
		events:  make(chan app.AudioEvent, 64),
		pending: map[int]chan reply{},
		target:  -1,
		chapter: -1,
		volume:  cfg.Volume,
	}
}

// Events returns the channel of reports from mpv.
func (p *Player) Events() <-chan app.AudioEvent {
	return p.events
}

// Args returns the mpv command line for the config and volume.
func Args(cfg Config, volume int) []string {
	args := []string{
		"--idle=yes",
		"--no-video",
		"--no-terminal",
		"--input-ipc-server=" + cfg.Socket,
		"--cdda-device=" + cfg.CDDADevice,
		"--cache=yes",
		"--volume=" + strconv.Itoa(volume),
		"--volume-max=100",
	}
	if cfg.CacheBytes > 0 {
		args = append(args, "--demuxer-max-bytes="+strconv.FormatInt(cfg.CacheBytes, 10))
	}
	if cfg.AudioDevice != "" {
		args = append(args, "--audio-device="+cfg.AudioDevice)
	}
	return args
}

// PlayTrack plays a track, starting mpv and loading the disc when needed.
func (p *Player) PlayTrack(ctx context.Context, track int) error {
	if err := p.ensure(ctx); err != nil {
		return err
	}
	if err := p.request(ctx, "set_property", "pause", false); err != nil {
		return err
	}
	p.mu.Lock()
	if p.file != "" {
		p.file, p.loaded, p.chapter, p.emitted = "", false, -1, 0
	}
	p.target = track - 1
	p.lastPos = time.Time{}
	loaded, same := p.loaded, p.chapter == track-1
	p.mu.Unlock()
	if !loaded {
		return p.request(ctx, "loadfile", "cdda://")
	}
	if err := p.request(ctx, "set_property", "chapter", track-1); err != nil {
		return err
	}
	if same {
		p.markStarted(track)
	}
	return nil
}

// PlayFile plays a file of the music folder, starting mpv when needed.
func (p *Player) PlayFile(ctx context.Context, path string) error {
	if err := p.ensure(ctx); err != nil {
		return err
	}
	if err := p.request(ctx, "set_property", "pause", false); err != nil {
		return err
	}
	p.mu.Lock()
	p.file, p.loaded, p.target, p.chapter, p.emitted = path, false, -1, -1, 0
	p.lastPos = time.Time{}
	p.mu.Unlock()
	return p.request(ctx, "loadfile", filepath.Join(p.cfg.MusicDir, filepath.FromSlash(path)))
}

// Pause pauses playback.
func (p *Player) Pause(ctx context.Context) error {
	return p.ifConnected(ctx, "set_property", "pause", true)
}

// Resume resumes playback.
func (p *Player) Resume(ctx context.Context) error {
	return p.ifConnected(ctx, "set_property", "pause", false)
}

// Stop stops playback and lets mpv release the drive.
func (p *Player) Stop(ctx context.Context) error {
	p.mu.Lock()
	p.target, p.file = -1, ""
	p.mu.Unlock()
	return p.ifConnected(ctx, "stop")
}

// Seek moves to pos in the loaded file. Reports of the old position, still on
// their way, are held back for a second.
func (p *Player) Seek(ctx context.Context, pos time.Duration) error {
	p.mu.Lock()
	p.lastPos = p.now()
	p.mu.Unlock()
	return p.ifConnected(ctx, "seek", pos.Seconds(), "absolute")
}

// SetVolume sets the volume, now and for the next time mpv is started.
func (p *Player) SetVolume(ctx context.Context, level int) error {
	p.mu.Lock()
	p.volume = level
	p.mu.Unlock()
	return p.ifConnected(ctx, "set_property", "volume", level)
}

// Close stops mpv. It never waits for the process to exit.
func (p *Player) Close() {
	p.mu.Lock()
	conn, proc := p.conn, p.proc
	p.mu.Unlock()
	if conn != nil {
		conn.Close()
	}
	if proc != nil {
		proc.Kill()
	}
}

func (p *Player) ifConnected(ctx context.Context, args ...any) error {
	p.mu.Lock()
	connected := p.conn != nil
	p.mu.Unlock()
	if !connected {
		return nil
	}
	return p.request(ctx, args...)
}

func (p *Player) ensure(ctx context.Context) error {
	p.startMu.Lock()
	defer p.startMu.Unlock()
	p.mu.Lock()
	if p.conn != nil {
		p.mu.Unlock()
		return nil
	}
	volume := p.volume
	p.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(p.cfg.Socket), 0o700); err != nil {
		return fmt.Errorf("mpv socket folder: %v: %w", err, domain.ErrPlayerUnavailable)
	}
	if err := sockfile.RemoveStale(p.cfg.Socket); err != nil {
		return fmt.Errorf("mpv socket: %v: %w", err, domain.ErrPlayerUnavailable)
	}
	proc, err := p.start(Args(p.cfg, volume))
	if err != nil {
		return fmt.Errorf("start mpv: %w", domain.ErrPlayerUnavailable)
	}
	exited := make(chan struct{})
	go func() {
		proc.Wait()
		close(exited)
		p.processExited(proc)
	}()
	conn, err := p.dial(ctx, exited)
	if err != nil {
		proc.Kill()
		return err
	}
	p.mu.Lock()
	p.conn, p.proc = conn, proc
	p.loaded, p.target, p.chapter, p.emitted, p.file = false, -1, -1, 0, ""
	p.mu.Unlock()
	go p.read(conn)
	for id, name := range map[int]string{observeChapter: "chapter", observeTimePos: "time-pos"} {
		if err := p.request(ctx, "observe_property", id, name); err != nil {
			conn.Close()
			return err
		}
	}
	return nil
}

func (p *Player) dial(ctx context.Context, exited <-chan struct{}) (net.Conn, error) {
	deadline := time.Now().Add(p.cfg.ConnectWait)
	for {
		conn, err := net.DialTimeout("unix", p.cfg.Socket, 200*time.Millisecond)
		if err == nil {
			return conn, nil
		}
		select {
		case <-exited:
			return nil, fmt.Errorf("mpv exited: %w", domain.ErrPlayerUnavailable)
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for mpv: %w", domain.ErrPlayerUnavailable)
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("mpv socket not ready: %w", domain.ErrPlayerUnavailable)
		}
	}
}

func (p *Player) processExited(proc Process) {
	p.mu.Lock()
	conn := p.conn
	own := p.proc == proc
	p.mu.Unlock()
	if own && conn != nil {
		conn.Close()
	}
}

func (p *Player) request(ctx context.Context, args ...any) error {
	p.mu.Lock()
	conn := p.conn
	p.nextID++
	id := p.nextID
	ch := make(chan reply, 1)
	p.pending[id] = ch
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
	}()
	if conn == nil {
		return fmt.Errorf("mpv is not running: %w", domain.ErrPlayerUnavailable)
	}
	if err := p.write(ctx, conn, map[string]any{"command": args, "request_id": id}); err != nil {
		return err
	}
	select {
	case r := <-ch:
		if r.err != "success" {
			return fmt.Errorf("mpv %v: %s", args[0], r.err)
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("mpv %v: %w", args[0], ctx.Err())
	}
}

func (p *Player) fire(args ...any) {
	p.mu.Lock()
	conn := p.conn
	p.mu.Unlock()
	if conn != nil {
		p.write(context.Background(), conn, map[string]any{"command": args})
	}
}

func (p *Player) write(ctx context.Context, conn net.Conn, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	p.wmu.Lock()
	defer p.wmu.Unlock()
	if dl, ok := ctx.Deadline(); ok {
		conn.SetWriteDeadline(dl)
	}
	if _, err := conn.Write(append(b, '\n')); err != nil {
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return fmt.Errorf("mpv write: %w", context.DeadlineExceeded)
		}
		return fmt.Errorf("mpv write: %w", domain.ErrPlayerUnavailable)
	}
	return nil
}

func (p *Player) read(conn net.Conn) {
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 4096), maxLine)
	for sc.Scan() {
		var m message
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if m.Event == "" {
			p.deliver(m)
			continue
		}
		p.onEvent(m)
	}
	p.disconnected(conn)
}

func (p *Player) deliver(m message) {
	p.mu.Lock()
	ch := p.pending[m.RequestID]
	p.mu.Unlock()
	if ch != nil {
		ch <- reply{err: m.Error}
	}
}

func (p *Player) disconnected(conn net.Conn) {
	p.mu.Lock()
	if p.conn != conn {
		p.mu.Unlock()
		return
	}
	proc := p.proc
	p.conn, p.proc = nil, nil
	p.loaded, p.target, p.chapter, p.emitted = false, -1, -1, 0
	for _, ch := range p.pending {
		select {
		case ch <- reply{err: "connection closed"}:
		default:
		}
	}
	p.mu.Unlock()
	conn.Close()
	if proc != nil {
		proc.Kill()
	}
	p.events <- app.AudioEvent{Kind: app.AudioDied}
}

func (p *Player) onEvent(m message) {
	switch m.Event {
	case "file-loaded":
		p.onFileLoaded()
	case "end-file":
		p.onEndFile(m.Reason)
	case "property-change":
		switch m.Name {
		case "chapter":
			p.onChapter(m.Data)
		case "time-pos":
			p.onTimePos(m.Data)
		}
	}
}

// onEndFile reports the end of what plays. A stop is also sent for the item
// that a new load replaces, so it keeps the track that is waited for.
func (p *Player) onEndFile(reason string) {
	p.mu.Lock()
	file, loaded := p.file, p.loaded
	p.loaded, p.chapter, p.emitted = false, -1, 0
	if reason == "eof" || reason == "error" {
		p.target = -1
	}
	p.mu.Unlock()
	switch {
	case reason == "error":
		p.events <- app.AudioEvent{Kind: app.AudioFailed, Path: file}
	case reason == "eof" && (file == "" || loaded):
		p.events <- app.AudioEvent{Kind: app.AudioEnded, Path: file}
	}
}

func (p *Player) onFileLoaded() {
	p.mu.Lock()
	p.loaded = true
	target, file := p.target, p.file
	p.mu.Unlock()
	if file != "" {
		p.events <- app.AudioEvent{Kind: app.AudioStarted, Path: file}
		return
	}
	switch {
	case target < 0:
	case target == 0:
		p.markStarted(1)
	default:
		p.fire("set_property", "chapter", target)
	}
}

func (p *Player) onChapter(data json.RawMessage) {
	var n *int
	if json.Unmarshal(data, &n) != nil || n == nil {
		return
	}
	p.mu.Lock()
	if p.file != "" {
		p.mu.Unlock()
		return
	}
	p.chapter = *n
	if p.target >= 0 {
		hit := *n == p.target
		p.mu.Unlock()
		if hit {
			p.markStarted(*n + 1)
		}
		return
	}
	if p.emitted == *n+1 {
		p.mu.Unlock()
		return
	}
	p.emitted = *n + 1
	p.mu.Unlock()
	p.events <- app.AudioEvent{Kind: app.AudioTrackChanged, Track: *n + 1}
}

func (p *Player) markStarted(track int) {
	p.mu.Lock()
	if p.target < 0 && p.emitted == track {
		p.mu.Unlock()
		return
	}
	p.target = -1
	p.emitted = track
	p.mu.Unlock()
	p.events <- app.AudioEvent{Kind: app.AudioStarted, Track: track}
}

func (p *Player) onTimePos(data json.RawMessage) {
	var sec *float64
	if json.Unmarshal(data, &sec) != nil || sec == nil {
		return
	}
	p.mu.Lock()
	now := p.now()
	if !p.lastPos.IsZero() && now.Sub(p.lastPos) < time.Second {
		p.mu.Unlock()
		return
	}
	p.lastPos = now
	p.mu.Unlock()
	select {
	case p.events <- app.AudioEvent{Kind: app.AudioPosition, Position: time.Duration(*sec * float64(time.Second))}:
	default:
	}
}

type execProcess struct{ cmd *exec.Cmd }

func (e *execProcess) Wait() error { return e.cmd.Wait() }
func (e *execProcess) Kill() error { return e.cmd.Process.Kill() }

func execStarter(binary string) Starter {
	return func(args []string) (Process, error) {
		cmd := exec.Command(binary, args...)
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		return &execProcess{cmd: cmd}, nil
	}
}
