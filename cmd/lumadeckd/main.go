// Command lumadeckd is the player service. It drives mpv and the CD drive and
// serves the protocol of docs/protocol.md on a Unix socket. "lumadeckd mpv" runs
// that mpv, with the same config.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/adapters/drive"
	"github.com/atamanahmet/lumadeck-hifi/internal/adapters/filestate"
	"github.com/atamanahmet/lumadeck-hifi/internal/adapters/inotify"
	"github.com/atamanahmet/lumadeck-hifi/internal/adapters/m3u"
	"github.com/atamanahmet/lumadeck-hifi/internal/adapters/metadata"
	"github.com/atamanahmet/lumadeck-hifi/internal/adapters/mpv"
	"github.com/atamanahmet/lumadeck-hifi/internal/adapters/musicfolder"
	"github.com/atamanahmet/lumadeck-hifi/internal/adapters/udev"
	"github.com/atamanahmet/lumadeck-hifi/internal/app"
	"github.com/atamanahmet/lumadeck-hifi/internal/config"
	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
	"github.com/atamanahmet/lumadeck-hifi/internal/server"
)

var version = "dev"

const (
	repoURL         = "https://github.com/atamanahmet/lumadeck-hifi"
	maxCoverBytes   = 150 << 10
	maxCacheEntries = 50
	volumeSaveDelay = time.Second
)

// songCounter joins the song lengths and the play counts for the service.
type songCounter struct {
	*app.Library
	*app.Plays
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "lumadeckd:", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", "", "config file, default ~/.config/lumadeck/player.json")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if *configPath == "" {
		*configPath = config.DefaultPath(os.Getenv, home)
	}
	cfg, err := config.Load(*configPath, os.Getenv, home)
	if err != nil {
		return err
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := filestate.New(cfg.StatePath)
	drv := drive.New(cfg.DriveDevice, nil)
	ranges := filestate.NewLoudness(filepath.Join(filepath.Dir(cfg.StatePath), "loudness.json"))
	level, _ := store.Load()
	audioConfig := mpv.Config{
		Binary:      cfg.MPVBinary,
		Socket:      cfg.MPVSocket,
		CDDADevice:  drv.Path(),
		MusicDir:    cfg.MusicDir,
		AudioDevice: cfg.AudioDevice,
		CacheBytes:  cfg.CacheBytes,
		Volume:      level,
		Range:       ranges.Load(),
	}
	switch flag.Arg(0) {
	case "":
	case "mpv":
		return runMPV(audioConfig)
	default:
		return fmt.Errorf("unknown command %q", flag.Arg(0))
	}
	audio := mpv.New(audioConfig, nil)
	changed := make(chan struct{}, 1)
	opts := []app.Option{app.WithDiscChanges(changed)}
	agent := "lumadeck-hifi/" + version + " ( " + repoURL + " )"
	var meta *metadata.Client
	if cfg.MetadataLookup {
		meta = metadata.NewClient(agent, maxCoverBytes)
		cache := metadata.NewCache(filepath.Join(filepath.Dir(cfg.StatePath), "meta"), maxCacheEntries)
		opts = append(opts, app.WithMetadata(meta, cache))
	}
	volume := app.NewDelayedVolume(store, volumeSaveDelay, log)
	svc := app.New(audio, drv, volume, app.Config{}, nil, log, opts...)

	musicChanged := make(chan struct{}, 1)
	watcher, err := inotify.New()
	if err != nil {
		log.Warn("music folder is not watched, it is scanned at start only", "error", err)
	}
	var watch func(string)
	if watcher != nil {
		watch = func(dir string) {
			if err := watcher.Add(dir); err != nil {
				log.Warn("folder not watched", "error", err)
			}
		}
	}
	folder := musicfolder.New(cfg.MusicDir, watch, log)
	library := app.NewLibrary(folder, app.LibraryConfig{
		Changes: musicChanged,
		Publish: svc.PublishLibrary,
	}, time.Now().UnixMilli(), log)

	plays := app.NewPlays(filestate.NewPlays(filepath.Join(filepath.Dir(cfg.StatePath), "plays.json")), svc.PublishPlayed, log)
	svc.CountPlays(songCounter{Library: library, Plays: plays})
	playlist := app.NewPlaylist(m3u.New(filepath.Join(cfg.MusicDir, domain.PlaylistFile)), time.Now().UnixMilli(), svc.PublishPlaylist, log)

	ln, err := server.Listen(cfg.SocketPath)
	if err != nil {
		return err
	}
	options := server.Options{
		Name:           "lumadeckd",
		Version:        version,
		MaxConnections: cfg.MaxConnections,
		Library:        library,
		Playlist:       playlist,
		Plays:          plays,
	}
	if meta != nil {
		options.Art = app.NewArt(meta, folder)
	}
	var lyrics app.LyricsSource
	if cfg.MetadataLookup {
		lyrics = metadata.NewLyricsClient(agent)
	}
	options.Lyrics = app.NewLyrics(lyrics, folder, log)
	options.Loudness = app.NewLoudness(audio, ranges, log)
	srv := server.New(svc, options, log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		svc.Run(ctx)
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := udev.New(drv.Path()).Run(ctx, changed); err != nil {
			log.Warn("disc changes are not watched, the disc is read at the next play", "error", err)
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		library.Run(ctx)
	}()

	if watcher != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := watcher.Run(ctx, musicChanged); err != nil {
				log.Warn("music folder is no longer watched", "error", err)
			}
		}()
	}

	log.Info("listening", "socket", cfg.SocketPath, "version", version)
	err = srv.Serve(ctx, ln)

	stop()
	wg.Wait()
	svc.Stop()
	audio.Close()
	if err := volume.Flush(); err != nil {
		log.Warn("volume not saved", "error", err)
	}
	log.Info("stopped")
	return err
}

// runMPV replaces this process with mpv.
func runMPV(cfg mpv.Config) error {
	path, args, err := mpv.Prepare(cfg)
	if err != nil {
		return err
	}
	return syscall.Exec(path, args, os.Environ())
}
