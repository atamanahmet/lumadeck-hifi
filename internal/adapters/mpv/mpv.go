// Package mpv plays CD tracks and music files through a running mpv that it talks
// to over mpv's JSON IPC socket.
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
	"strconv"
	"sync"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/app"
	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

const (
	observeChapter = 1
	observeTimePos = 2
	observeLength  = 3
	maxLine        = 1 << 20
	closeWait      = time.Second
)

// Config says where mpv listens and how it is run.
type Config struct {
	Binary      string
	Socket      string
	CDDADevice  string
	MusicDir    string
	AudioDevice string
	CacheBytes  int64
	Volume      int
	Range       domain.VolumeRange
	ConnectWait time.Duration
}

// Player implements app.Audio on top of mpv.
type Player struct {
	cfg    Config
	now    func() time.Time
	events chan app.AudioEvent

	startMu sync.Mutex
	wmu     sync.Mutex

	mu      sync.Mutex
	conn    net.Conn
	nextID  int
	pending map[int]chan reply
	loaded  bool
	target  int
	chapter int
	emitted int
	volume  int
	rng     domain.VolumeRange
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

// New returns a player. A nil now uses the clock.
func New(cfg Config, now func() time.Time) *Player {
	if cfg.ConnectWait <= 0 {
		cfg.ConnectWait = 10 * time.Second
	}
	if now == nil {
		now = time.Now
	}
	return &Player{
		cfg:     cfg,
		now:     now,
		events:  make(chan app.AudioEvent, 64),
		pending: map[int]chan reply{},
		target:  -1,
		chapter: -1,
		volume:  cfg.Volume,
		rng:     rangeOf(cfg),
	}
}

// Events returns the channel of reports from mpv.
func (p *Player) Events() <-chan app.AudioEvent {
	return p.events
}

// PlayTrack plays a track, loading the disc when needed.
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

// PlayFile plays a file of the music folder.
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

// Renamed changes the path reported for the file that plays. mpv keeps the file
// open, so nothing is loaded again.
func (p *Player) Renamed(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.file != "" {
		p.file = path
	}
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

// softVolume turns a level into mpv's volume so that equal steps sound equal,
// level 1 at r.MinDB and MaxVolume at r.MaxDB. mpv's volume is cubic, which
// leaves the low levels silent.
func softVolume(level int, r domain.VolumeRange) float64 {
	if level <= 0 {
		return 0
	}
	db := float64(r.MinDB) + float64(r.MaxDB-r.MinDB)*float64(level-1)/(domain.MaxVolume-1)
	return shortFloat(100 * math.Pow(10, db/60))
}

// shortFloat keeps four digits of v, however small it is.
func shortFloat(v float64) float64 {
	short, err := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 4, 64), 64)
	if err != nil {
		return v
	}
	return short
}

// rangeOf is the configured range, or the default when none is set.
func rangeOf(cfg Config) domain.VolumeRange {
	if cfg.Range == (domain.VolumeRange{}) {
		return domain.DefaultVolumeRange
	}
	return cfg.Range
}

// SetVolume sets the volume, now and for the next connection to mpv.
func (p *Player) SetVolume(ctx context.Context, level int) error {
	p.mu.Lock()
	p.volume = level
	soft := softVolume(level, p.rng)
	p.mu.Unlock()
	return p.ifConnected(ctx, "set_property", "volume", soft)
}

// SetRange sets how loud the levels are, now and for the next connection to mpv.
func (p *Player) SetRange(ctx context.Context, r domain.VolumeRange) error {
	p.mu.Lock()
	p.rng = r
	soft := softVolume(p.volume, r)
	p.mu.Unlock()
	return p.ifConnected(ctx, "set_property", "volume", soft)
}

// Close stops what plays and leaves mpv running.
func (p *Player) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), closeWait)
	defer cancel()
	p.mu.Lock()
	conn := p.conn
	p.conn = nil
	p.mu.Unlock()
	if conn != nil {
		p.write(ctx, conn, map[string]any{"command": []any{"stop"}})
		conn.Close()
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

// ensure connects to mpv, waiting while it starts, and leaves it stopped at the
// saved volume.
func (p *Player) ensure(ctx context.Context) error {
	p.startMu.Lock()
	defer p.startMu.Unlock()
	p.mu.Lock()
	if p.conn != nil {
		p.mu.Unlock()
		return nil
	}
	volume := softVolume(p.volume, p.rng)
	p.mu.Unlock()

	conn, err := p.dial(ctx)
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.conn = conn
	p.loaded, p.target, p.chapter, p.emitted, p.file = false, -1, -1, 0, ""
	p.mu.Unlock()
	go p.read(conn)
	for _, command := range [][]any{
		{"stop"},
		{"set_property", "volume", volume},
		{"observe_property", observeChapter, "chapter"},
		{"observe_property", observeTimePos, "time-pos"},
		{"observe_property", observeLength, "duration"},
	} {
		if err := p.request(ctx, command...); err != nil {
			conn.Close()
			return err
		}
	}
	return nil
}

func (p *Player) dial(ctx context.Context) (net.Conn, error) {
	deadline := time.Now().Add(p.cfg.ConnectWait)
	for {
		conn, err := net.DialTimeout("unix", p.cfg.Socket, 200*time.Millisecond)
		if err == nil {
			return conn, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for mpv: %w", domain.ErrPlayerUnavailable)
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("mpv socket not ready: %w", domain.ErrPlayerUnavailable)
		}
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
	p.conn = nil
	p.loaded, p.target, p.chapter, p.emitted = false, -1, -1, 0
	for _, ch := range p.pending {
		select {
		case ch <- reply{err: "connection closed"}:
		default:
		}
	}
	p.mu.Unlock()
	conn.Close()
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
		case "duration":
			p.onLength(m.Data)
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

func (p *Player) onLength(data json.RawMessage) {
	var sec *float64
	if json.Unmarshal(data, &sec) != nil || sec == nil || *sec <= 0 {
		return
	}
	p.mu.Lock()
	file := p.file
	p.mu.Unlock()
	if file != "" {
		p.events <- app.AudioEvent{Kind: app.AudioLength, Path: file, Length: time.Duration(*sec * float64(time.Second))}
	}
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
