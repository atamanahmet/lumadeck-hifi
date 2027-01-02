package musicfolder

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// lyricsPath is the LRC file beside the song.
func lyricsPath(song string) string {
	return strings.TrimSuffix(song, path.Ext(song)) + ".lrc"
}

// Lyrics returns the saved LRC text of the song, false when there is none.
func (f *Folder) Lyrics(song string) (string, bool, error) {
	root, err := os.OpenRoot(f.root)
	if err != nil {
		return "", false, err
	}
	defer root.Close()
	data, err := root.ReadFile(filepath.FromSlash(lyricsPath(song)))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read lyrics: %w", err)
	}
	return string(data), true, nil
}

// SaveLyrics keeps the LRC text beside the song. A file that is there stays.
func (f *Folder) SaveLyrics(song, text string) error {
	root, err := os.OpenRoot(f.root)
	if err != nil {
		return err
	}
	defer root.Close()
	err = saveNew(root, lyricsPath(song), []byte(text))
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	return err
}

// ReplaceLyrics writes the LRC text beside the song over the one that is there.
func (f *Folder) ReplaceLyrics(song, text string) error {
	root, err := os.OpenRoot(f.root)
	if err != nil {
		return err
	}
	defer root.Close()
	return replaceFile(root, lyricsPath(song), []byte(text))
}
