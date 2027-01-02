package musicfolder

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func TestLyricsLiveBesideTheSongAndGoWithIt(t *testing.T) {
	root := t.TempDir()
	write(t, root, "Album/song.flac", header)
	f := New(root, nil, slog.Default())
	if _, ok, err := f.Lyrics("Album/song.flac"); ok || err != nil {
		t.Fatalf("Lyrics before saving = %v, %v, want none", ok, err)
	}

	if err := f.SaveLyrics("Album/song.flac", "[00:01.00]first"); err != nil {
		t.Fatalf("SaveLyrics = %v, want nil", err)
	}
	if err := f.SaveLyrics("Album/song.flac", "[00:01.00]second"); err != nil {
		t.Fatalf("second SaveLyrics = %v, want nil", err)
	}

	if got, ok, err := f.Lyrics("Album/song.flac"); got != "[00:01.00]first" || !ok || err != nil {
		t.Errorf("Lyrics = %q, %v, %v, want the first text", got, ok, err)
	}
	if err := f.Delete([]string{"Album/song.flac"}); err != nil {
		t.Fatalf("Delete = %v, want nil", err)
	}
	if _, err := os.Stat(filepath.Join(root, "Album", "song.lrc")); !os.IsNotExist(err) {
		t.Errorf("lyrics file after delete: %v, want gone", err)
	}
}
