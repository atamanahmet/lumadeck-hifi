package musicfolder

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// header is a FLAC file with no tags and no known length.
var header = append([]byte("fLaC\x80\x00\x00\x22"), make([]byte, 34)...)

func write(t *testing.T, root, name string, data []byte) string {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return full
}

func paths(t *testing.T, f *Folder) []string {
	t.Helper()
	songs, err := f.Scan(context.Background())
	if err != nil {
		t.Fatalf("Scan error = %v, want nil", err)
	}
	var out []string
	for _, s := range songs {
		out = append(out, s.Path+" "+s.Title)
	}
	return out
}

func equal(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("songs = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("songs = %q, want %q", got, want)
		}
	}
}

func TestScanListsOnlyVisibleSongFiles(t *testing.T) {
	root := t.TempDir()
	write(t, root, "Album/01 One.FLAC", header)
	write(t, root, "loose.flac", header)
	write(t, root, "song.mp3", []byte("no tags read"))
	write(t, root, "tone.WAV", []byte("no tags read"))
	write(t, root, "voice.Opus", []byte("no tags read"))
	write(t, root, "notes.pdf", []byte("not a song"))
	write(t, root, "notes.txt", header)
	write(t, root, ".hidden.flac", header)
	write(t, root, ".trash/old.flac", header)
	write(t, root, "broken.flac", []byte("not audio"))
	outside := write(t, t.TempDir(), "secret.flac", header)
	if err := os.Symlink(outside, filepath.Join(root, "link.flac")); err != nil {
		t.Log("symlinks not available here:", err)
	}
	var dirs []string
	f := New(root, func(d string) { dirs = append(dirs, filepath.Base(d)) }, slog.Default())

	equal(t, paths(t, f), "Album/01 One.FLAC 01 One", "loose.flac loose", "song.mp3 song", "tone.WAV tone", "voice.Opus voice")
	equal(t, dirs, filepath.Base(root), "Album")
}

func TestScanSeesNewChangedAndRemovedFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Music")
	f := New(root, nil, slog.Default())
	equal(t, paths(t, f))

	a := write(t, root, "a.flac", header[:10])
	equal(t, paths(t, f))

	write(t, root, "a.flac", header)
	write(t, root, "b.flac", header)
	equal(t, paths(t, f), "a.flac a", "b.flac b")

	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(a, later, later); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "b.flac")); err != nil {
		t.Fatal(err)
	}
	songs, err := f.Scan(context.Background())
	if err != nil || len(songs) != 1 || songs[0].Added.Unix() != birthTime(a, later).Unix() {
		t.Errorf("Scan = %+v, %v, want only a.flac, read again", songs, err)
	}
}
