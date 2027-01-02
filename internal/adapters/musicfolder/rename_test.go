package musicfolder

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

func TestRenameNeverReplacesAndStaysInside(t *testing.T) {
	root := t.TempDir()
	write(t, root, "A/Old/1.flac", header)
	if err := os.Mkdir(filepath.Join(root, "A", "Empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, root, ".trash/x.flac", header)
	f := New(root, nil, slog.Default())

	for _, c := range []struct {
		from, to string
		want     error
	}{
		{"A/Old", "A/Empty", domain.ErrNameTaken},
		{"A/Old/1.flac", "A/Gone/1.flac", domain.ErrNoSuchFile},
		{"A/Old/1.flac", "Saved.m3u", domain.ErrNoSuchFile},
		{"A/Gone", "A/New", domain.ErrNoSuchFile},
		{".", "New", domain.ErrNoSuchFile},
		{".trash", "trash", domain.ErrNoSuchFile},
	} {
		if err := f.Rename(c.from, c.to); !errors.Is(err, c.want) {
			t.Errorf("Rename(%q, %q) = %v, want %v", c.from, c.to, err, c.want)
		}
	}

	if err := f.Rename("A/Old", "A/New"); err != nil {
		t.Fatalf("Rename error = %v, want nil", err)
	}
	if _, err := os.Stat(filepath.Join(root, "A", "New", "1.flac")); err != nil {
		t.Errorf("renamed song: %v", err)
	}
}

func TestAMovedSongTakesItsLyricsAlong(t *testing.T) {
	root := t.TempDir()
	write(t, root, "A/1.flac", header)
	write(t, root, "A/1.lrc", []byte("[00:01.00]line"))
	write(t, root, "B/cover.jpg", []byte("x"))
	f := New(root, nil, slog.Default())

	if err := f.Rename("A/1.flac", "B/One.flac"); err != nil {
		t.Fatalf("Rename error = %v, want nil", err)
	}

	if text, ok, err := f.Lyrics("B/One.flac"); err != nil || !ok || text == "" {
		t.Errorf("Lyrics = %q %v %v, want the moved text", text, ok, err)
	}
}

func TestFilesListsEverythingButHiddenNamesThePlaylistAndSongLyrics(t *testing.T) {
	root := t.TempDir()
	write(t, root, "song.flac", header)
	write(t, root, "song.lrc", []byte("x"))
	write(t, root, "lost.lrc", []byte("x"))
	write(t, root, "junk.tmp", []byte("abc"))
	write(t, root, "Saved.m3u", []byte("x"))
	write(t, root, ".new.part", []byte("x"))
	f := New(root, nil, slog.Default())
	if err := f.Mkdir("Album"); err != nil {
		t.Fatalf("Mkdir error = %v, want nil", err)
	}

	entries, err := f.Files("")
	if err != nil {
		t.Fatalf("Files error = %v, want nil", err)
	}

	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	if want := []string{"Album", "junk.tmp", "lost.lrc", "song.flac"}; !slices.Equal(names, want) {
		t.Errorf("names = %v, want %v", names, want)
	}
	if err := f.Delete([]string{"Saved.m3u"}); !errors.Is(err, domain.ErrNoSuchFile) {
		t.Errorf("Delete playlist = %v, want no such file", err)
	}
	if err := f.Delete([]string{"junk.tmp"}); err != nil {
		t.Errorf("Delete junk = %v, want nil", err)
	}
}
