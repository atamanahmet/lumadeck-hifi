package app

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

type fakeLyrics struct {
	saved map[string]string
	text  string
	err   error
	asked int
}

func (f *fakeLyrics) Lyrics(path string) (string, bool, error) {
	text, ok := f.saved[path]
	return text, ok, nil
}

func (f *fakeLyrics) SaveLyrics(path, text string) error {
	f.saved[path] = text
	return nil
}

func (f *fakeLyrics) ReplaceLyrics(path, text string) error {
	f.saved[path] = text
	return nil
}

type lyricsSource struct{ *fakeLyrics }

func (s lyricsSource) Lyrics(context.Context, domain.Song) (string, error) {
	s.asked++
	return s.text, s.err
}

func TestLyricsAreAskedForOnceAndSaved(t *testing.T) {
	f := &fakeLyrics{saved: map[string]string{}, text: "[00:01.00]line"}
	l := NewLyrics(lyricsSource{f}, f, slog.Default())
	song := domain.Song{Path: "a/b.flac", Artist: "a", Title: "b", Length: time.Minute}

	for range 2 {
		lines, _, err := l.Of(context.Background(), song)
		if err != nil || len(lines) != 1 || lines[0].Text != "line" {
			t.Fatalf("Of = %v, %v, want one line", lines, err)
		}
	}

	if f.asked != 1 || f.saved["a/b.flac"] != f.text {
		t.Errorf("asked %d times, saved %q, want once and the text", f.asked, f.saved["a/b.flac"])
	}
}

func TestLyricsAreAskedForAgainWhenTheSavedFileIsGone(t *testing.T) {
	f := &fakeLyrics{saved: map[string]string{}, text: "[00:01.00]line"}
	l := NewLyrics(lyricsSource{f}, f, slog.Default())
	song := domain.Song{Path: "a/b.flac", Artist: "a", Title: "b", Length: time.Minute}

	for range 2 {
		lines, _, err := l.Of(context.Background(), song)
		if err != nil || len(lines) != 1 {
			t.Fatalf("Of = %v, %v, want one line", lines, err)
		}
		delete(f.saved, song.Path)
	}

	if f.asked != 2 {
		t.Errorf("asked %d times, want 2", f.asked)
	}
}

func TestMissingLyricsAreRememberedAndFailuresAreNot(t *testing.T) {
	f := &fakeLyrics{saved: map[string]string{}, err: domain.ErrLyricsBusy}
	l := NewLyrics(lyricsSource{f}, f, slog.Default())
	song := domain.Song{Path: "x.flac", Artist: "a", Title: "x", Length: time.Minute}

	if _, _, err := l.Of(context.Background(), song); !errors.Is(err, domain.ErrLyricsBusy) {
		t.Fatalf("Of error = %v, want busy", err)
	}
	f.err = nil
	for range 2 {
		if lines, _, err := l.Of(context.Background(), song); err != nil || len(lines) != 0 {
			t.Fatalf("Of = %v, %v, want no lines", lines, err)
		}
	}

	if f.asked != 2 || len(f.saved) != 0 {
		t.Errorf("asked %d times, saved %v, want 2 and nothing", f.asked, f.saved)
	}
}

func TestAShiftIsSavedWithTheLyrics(t *testing.T) {
	f := &fakeLyrics{saved: map[string]string{"a.flac": "[00:02.00]line"}}
	l := NewLyrics(nil, f, slog.Default())
	song := domain.Song{Path: "a.flac"}

	if _, _, err := l.Shift(song, time.Second); err != nil {
		t.Fatalf("Shift error = %v, want nil", err)
	}
	lines, shift, err := l.Of(context.Background(), song)

	if err != nil || shift != time.Second || len(lines) != 1 || lines[0].At != 3*time.Second {
		t.Errorf("Of = %v, %v, %v, want the line at 3 s", lines, shift, err)
	}
	if _, _, err := l.Shift(song, time.Minute); !errors.Is(err, domain.ErrInvalidShift) {
		t.Errorf("Shift by a minute = %v, want invalid", err)
	}
	if _, _, err := l.Shift(domain.Song{Path: "none.flac"}, 0); !errors.Is(err, domain.ErrNoSuchFile) {
		t.Errorf("Shift without lyrics = %v, want no such file", err)
	}
}
