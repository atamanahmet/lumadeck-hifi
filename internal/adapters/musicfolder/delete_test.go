package musicfolder

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

func TestDeleteRemovesSongsAndWholeFolders(t *testing.T) {
	root := t.TempDir()
	song := write(t, root, "a.flac", header)
	write(t, root, "Album/1.flac", header)
	cover := write(t, root, "Album/cover.jpg", header)

	if err := New(root, nil, slog.Default()).Delete([]string{"a.flac", "Album", "Album/1.flac"}); err != nil {
		t.Fatalf("Delete error = %v, want nil", err)
	}

	for _, gone := range []string{song, cover, filepath.Dir(cover)} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("%s still exists", gone)
		}
	}
}

func TestDeleteRemovesAPictureAndKeepsItsSongs(t *testing.T) {
	root := t.TempDir()
	song := write(t, root, "Album/1.flac", header)
	pictures := []string{"Album/cover.jpg", "Album/art-2.JPEG", "Album/art-3.png"}
	for _, p := range pictures {
		write(t, root, p, header)
	}

	if err := New(root, nil, slog.Default()).Delete(pictures); err != nil {
		t.Fatalf("Delete(%q) error = %v, want nil", pictures, err)
	}

	for _, p := range pictures {
		if _, err := os.Stat(filepath.Join(root, p)); !os.IsNotExist(err) {
			t.Errorf("%s still exists", p)
		}
	}
	if _, err := os.Stat(song); err != nil {
		t.Errorf("%s was removed", song)
	}
}

func TestDeleteRefusesEverythingElseAndRemovesNothing(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "Music")
	song := write(t, root, "a.flac", header)
	write(t, root, "Saved.m3u", header)
	write(t, root, ".trash/x.flac", header)
	outside := write(t, parent, "secret.flac", header)
	f := New(root, nil, slog.Default())

	for _, bad := range []string{"", ".", "..", "../secret.flac", "Album/../../secret.flac", outside, "Saved.m3u", ".trash", "missing.flac"} {
		if err := f.Delete([]string{"a.flac", bad}); !errors.Is(err, domain.ErrNoSuchFile) {
			t.Errorf("Delete(%q) error = %v, want no such file", bad, err)
		}
	}

	for _, kept := range []string{song, outside} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s was removed", kept)
		}
	}
}
