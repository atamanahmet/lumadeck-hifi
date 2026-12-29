package app

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

type scriptedSource struct{ scans chan []domain.Song }

func (scriptedSource) Delete([]string) error { return nil }

func (s scriptedSource) Scan(ctx context.Context) ([]domain.Song, error) {
	select {
	case songs := <-s.scans:
		return songs, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestLibraryRaisesTheRevisionOnlyWhenTheSongsChange(t *testing.T) {
	source := scriptedSource{scans: make(chan []domain.Song)}
	changes := make(chan struct{})
	published := make(chan int64, 8)
	l := NewLibrary(source, LibraryConfig{Changes: changes, Quiet: time.Millisecond, Publish: func(r int64) { published <- r }}, 100, slog.Default())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		l.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	want := func(revision int64) {
		t.Helper()
		select {
		case got := <-published:
			if got != revision {
				t.Fatalf("published revision = %d, want %d", got, revision)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no publish, want revision %d", revision)
		}
	}
	one := []domain.Song{{Path: "a.flac", Genres: []string{"Rock"}}}

	want(100)
	source.scans <- one
	want(101)
	changes <- struct{}{}
	source.scans <- []domain.Song{{Path: "a.flac", Genres: []string{"Rock"}}}
	changes <- struct{}{}
	source.scans <- []domain.Song{{Path: "a.flac", Genres: []string{"Metal"}}}

	want(102)
	if songs, revision := l.Songs(); revision != 102 || songs[0].Genres[0] != "Metal" {
		t.Errorf("Songs = %+v, %d, want the Metal song at 102", songs, revision)
	}
}
