package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

const (
	// lyricsBudget keeps every reply within the 30 seconds a gateway waits.
	lyricsBudget = 20 * time.Second
	keptMisses   = 500
)

// LyricsSource finds LRC text on the network, empty when there is none.
type LyricsSource interface {
	Lyrics(ctx context.Context, song domain.Song) (string, error)
}

// LyricsStore keeps LRC text beside the songs.
type LyricsStore interface {
	Lyrics(path string) (string, bool, error)
	SaveLyrics(path, text string) error
	ReplaceLyrics(path, text string) error
}

// Lyrics reads saved lyrics and fetches the missing ones.
type Lyrics struct {
	source LyricsSource
	store  LyricsStore
	log    *slog.Logger
	misses memo[struct{}]
}

// NewLyrics returns the service. A nil source reads saved lyrics only.
func NewLyrics(source LyricsSource, store LyricsStore, log *slog.Logger) *Lyrics {
	return &Lyrics{source: source, store: store, log: log, misses: memo[struct{}]{size: keptMisses}}
}

// Of returns the timed lines of the song, none when there are no lyrics for it,
// and the shift that is already in their times.
func (l *Lyrics) Of(ctx context.Context, song domain.Song) ([]domain.LyricLine, time.Duration, error) {
	text, saved, err := l.store.Lyrics(song.Path)
	if err != nil {
		return nil, 0, err
	}
	if !saved {
		if text, err = l.fetch(ctx, song); err != nil {
			return nil, 0, err
		}
	}
	return domain.ParseLRC(text), domain.LyricShift(text), nil
}

// Shift moves the saved lines of the song to show shift later than written, and
// returns them.
func (l *Lyrics) Shift(song domain.Song, shift time.Duration) ([]domain.LyricLine, time.Duration, error) {
	if shift.Abs() > domain.MaxLyricShift {
		return nil, 0, domain.ErrInvalidShift
	}
	text, saved, err := l.store.Lyrics(song.Path)
	if err != nil {
		return nil, 0, err
	}
	if !saved {
		return nil, 0, domain.ErrNoSuchFile
	}
	text = domain.ShiftLRC(text, shift)
	if err := l.store.ReplaceLyrics(song.Path, text); err != nil {
		return nil, 0, err
	}
	return domain.ParseLRC(text), shift, nil
}

// fetch asks the source for the lyrics of a song and saves them, empty when
// there are none.
func (l *Lyrics) fetch(ctx context.Context, song domain.Song) (string, error) {
	if song.Artist == "" || song.Length == 0 {
		return "", nil
	}
	if l.source == nil {
		return "", domain.ErrNoNetwork
	}
	ctx, cancel := context.WithTimeout(ctx, lyricsBudget)
	defer cancel()
	var text string
	_, err := l.misses.get(song.Path, func() (struct{}, error) {
		found, err := l.source.Lyrics(ctx, song)
		if err != nil {
			return struct{}{}, err
		}
		if len(domain.ParseLRC(found)) == 0 {
			return struct{}{}, nil
		}
		text = found
		if err := l.store.SaveLyrics(song.Path, found); err != nil {
			l.log.Warn("lyrics not saved", "path", song.Path, "error", err)
		}
		return struct{}{}, nil
	})
	if text != "" {
		l.misses.forget(song.Path)
	}
	return text, err
}
