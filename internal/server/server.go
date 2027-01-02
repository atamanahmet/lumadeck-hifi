// Package server speaks the protocol of docs/protocol.md on a Unix socket.
package server

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/app"
	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
	"github.com/atamanahmet/lumadeck-hifi/internal/sockfile"
)

// Backend is what the server needs from the player service.
type Backend interface {
	State() domain.State
	Disc() (domain.Disc, bool)
	Play(track int) (domain.State, error)
	PlayFiles(paths []string, index int) (domain.State, error)
	Forget(paths []string)
	Rename(from, to string)
	Pause() (domain.State, error)
	Stop() (domain.State, error)
	Next() (domain.State, error)
	Prev() (domain.State, error)
	SetVolume(level int) (domain.State, error)
	SetVolumeMax(highest int) (domain.State, error)
	Seek(pos time.Duration) (domain.State, error)
	SetShuffle(on bool) (domain.State, error)
	Eject() (domain.State, error)
	SelectRelease(id string) (domain.Disc, error)
	Cover() ([]byte, error)
	Subscribe() *app.Subscription
	SetTopics(sub *app.Subscription, t app.Topics)
	Unsubscribe(sub *app.Subscription)
}

// Library is the song list. Without one the list is empty.
type Library interface {
	Songs() ([]domain.Song, int64)
	Has(paths []string) bool
	Song(path string) (domain.Song, bool)
	Delete(paths []string) error
	Rename(from, to string) error
	Move(paths []string, to string) ([][2]string, error)
	Files(folder string) ([]domain.FileEntry, error)
	Mkdir(path string) error
}

// Playlist is the list of preferred songs.
type Playlist interface {
	Paths() ([]string, error)
	Add(paths []string) ([]string, error)
	Remove(paths []string) ([]string, error)
	Forget(removed []string)
	Rename(from, to string)
}

// Plays knows how often songs were played.
type Plays interface {
	Of(path string) int
	Forget(removed []string)
	Rename(from, to string)
}

// Options sets the server limits.
type Options struct {
	Library        Library
	Playlist       Playlist
	Plays          Plays
	Art            Art
	Lyrics         Lyrics
	Loudness       Loudness
	Name           string
	Version        string
	MaxConnections int
	WriteTimeout   time.Duration
	MaxLine        int
}

// Server accepts clients.
type Server struct {
	be    Backend
	opt   Options
	log   *slog.Logger
	slots chan struct{}

	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

// New returns a server. Zero options get defaults.
func New(be Backend, opt Options, log *slog.Logger) *Server {
	if opt.MaxConnections <= 0 {
		opt.MaxConnections = 8
	}
	if opt.WriteTimeout <= 0 {
		opt.WriteTimeout = 10 * time.Second
	}
	if opt.MaxLine <= 0 {
		opt.MaxLine = 256 << 10
	}
	if log == nil {
		log = slog.Default()
	}
	return &Server{
		be:    be,
		opt:   opt,
		log:   log,
		slots: make(chan struct{}, opt.MaxConnections),
		conns: map[net.Conn]struct{}{},
	}
}

// Listen opens the socket. The folder is private to the owner. A socket left
// by a crashed run is replaced, a socket of a running service is an error.
func Listen(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err == nil {
		c, derr := net.DialTimeout("unix", path, time.Second)
		if derr == nil {
			c.Close()
			return nil, fmt.Errorf("another service is already listening on %s", path)
		}
		if err := sockfile.RemoveStale(path); err != nil {
			return nil, err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	os.Chmod(path, 0o600)
	return ln, nil
}

// Serve accepts clients until ctx ends, then closes every connection and waits for them.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	var wg sync.WaitGroup
	go func() {
		<-ctx.Done()
		ln.Close()
		s.closeAll()
	}()
	for {
		c, err := ln.Accept()
		if err != nil {
			wg.Wait()
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case s.slots <- struct{}{}:
		default:
			s.log.Warn("connection refused, too many clients")
			c.Close()
			continue
		}
		s.track(c, true)
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-s.slots }()
			defer s.track(c, false)
			s.serveConn(ctx, c)
		}()
	}
}

func (s *Server) track(c net.Conn, add bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if add {
		s.conns[c] = struct{}{}
	} else {
		delete(s.conns, c)
	}
}

func (s *Server) closeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		c.Close()
	}
}
