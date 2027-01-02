// Package musicfolder lists the songs in the music folder. It remembers what it
// read, so a new scan only reads new and changed files.
package musicfolder

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/atamanahmet/lumadeck-hifi/internal/adapters/flac"
	"github.com/atamanahmet/lumadeck-hifi/internal/adapters/mp3"
	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

type entry struct {
	size    int64
	changed time.Time
	song    domain.Song
	valid   bool
}

// Folder is the music folder. It is not safe for concurrent use.
type Folder struct {
	root  string
	onDir func(dir string)
	log   *slog.Logger
	cache map[string]entry
}

// New returns the folder at root. A non nil onDir is called for each folder
// before its files are listed, so a watcher misses no change.
func New(root string, onDir func(dir string), log *slog.Logger) *Folder {
	return &Folder{root: root, onDir: onDir, log: log, cache: map[string]entry{}}
}

// Scan makes the folder when it is missing and returns its songs, ordered by
// path as the folders are walked. Symbolic links inside are not followed.
func (f *Folder) Scan(ctx context.Context) ([]domain.Song, error) {
	if err := os.MkdirAll(f.root, 0o700); err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(f.root)
	if err != nil {
		return nil, err
	}
	var songs []domain.Song
	seen := map[string]entry{}
	err = filepath.WalkDir(root, func(full string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if full == root {
				return err
			}
			f.log.Warn("music not listed", "path", full, "error", err)
			return nil
		}
		hidden := full != root && strings.HasPrefix(d.Name(), ".")
		if d.IsDir() {
			if hidden {
				return filepath.SkipDir
			}
			if f.onDir != nil {
				f.onDir(full)
			}
			return nil
		}
		if hidden || !d.Type().IsRegular() || !isSong(d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !utf8.ValidString(rel) {
			f.log.Warn("music not listed, its name is not UTF-8", "path", full)
			return nil
		}
		e, ok := f.entry(full, rel, d)
		if !ok {
			return nil
		}
		seen[rel] = e
		if e.valid {
			songs = append(songs, e.song)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	f.cache = seen
	return songs, nil
}

// entry returns the cached entry of a file, or reads the file when it changed.
// It returns false when the file cannot be read now.
func (f *Folder) entry(full, rel string, d fs.DirEntry) (entry, bool) {
	fi, err := d.Info()
	if err != nil {
		return entry{}, false
	}
	if e, ok := f.cache[rel]; ok && e.size == fi.Size() && e.changed.Equal(fi.ModTime()) {
		return e, true
	}
	e := entry{size: fi.Size(), changed: fi.ModTime()}
	read, err := readSong(full)
	if errors.Is(err, flac.ErrFormat) {
		f.log.Warn("music not listed", "path", full, "error", err)
		return e, true
	}
	if err != nil {
		f.log.Warn("music not listed", "path", full, "error", err)
		return entry{}, false
	}
	e.song, e.valid = song(rel, birthTime(full, fi.ModTime()), read), true
	return e, true
}

// isSong reports whether name has the ending of a playable file.
func isSong(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".flac", ".mp3", ".wav", ".ogg", ".opus", ".m4a", ".aac":
		return true
	}
	return false
}

// readSong returns what a FLAC or MP3 file says about itself. Other song files
// have no tags read, so they give an empty song.
func readSong(full string) (domain.Song, error) {
	file, err := os.Open(full)
	if err != nil {
		return domain.Song{}, err
	}
	defer file.Close()
	switch strings.ToLower(filepath.Ext(full)) {
	case ".flac":
		info, err := flac.Read(file)
		return flacSong(info), err
	case ".mp3":
		return mp3.Read(file)
	}
	return domain.Song{}, nil
}

func flacSong(info flac.Info) domain.Song {
	var year int
	if len(info.Date) >= 4 {
		year = leadingNumber(info.Date[:4])
	}
	return domain.Song{
		Title:  info.Title,
		Artist: info.Artist,
		Album:  info.Album,
		Genres: info.Genres,
		Year:   year,
		Number: leadingNumber(info.TrackNumber),
		Length: info.Length,
	}
}

// song completes what was read with the path, the time and a title from the
// file name when there is none.
func song(rel string, added time.Time, read domain.Song) domain.Song {
	if read.Title == "" {
		name := filepath.Base(rel)
		read.Title = strings.TrimSuffix(name, filepath.Ext(name))
	}
	read.Path, read.Added = rel, added
	return read
}

// leadingNumber returns the digits at the start of s as a number, or 0.
func leadingNumber(s string) int {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, err := strconv.Atoi(s[:end])
	if err != nil {
		return 0
	}
	return n
}
