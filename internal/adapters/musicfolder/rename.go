package musicfolder

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// CanRename tells why the file or folder at from cannot become to.
func (f *Folder) CanRename(from, to string) error {
	root, err := os.OpenRoot(f.root)
	if err != nil {
		return err
	}
	defer root.Close()
	if !changeable(from) {
		return fmt.Errorf("%q: %w", from, domain.ErrNoSuchFile)
	}
	if fi, err := root.Lstat(filepath.FromSlash(from)); err != nil || !fi.IsDir() && !fi.Mode().IsRegular() {
		return fmt.Errorf("%q: %w", from, domain.ErrNoSuchFile)
	}
	if !changeable(to) || path.Dir(to) != "." && !isFolder(root, path.Dir(to)) {
		return fmt.Errorf("%q: %w", to, domain.ErrNoSuchFile)
	}
	switch _, err := root.Lstat(filepath.FromSlash(to)); {
	case err == nil:
		return fmt.Errorf("%q: %w", to, domain.ErrNameTaken)
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	return nil
}

// Rename moves a file or folder from the path from to the path to. It never
// replaces anything. The lyrics of a song go with it.
func (f *Folder) Rename(from, to string) error {
	if err := f.CanRename(from, to); err != nil {
		return err
	}
	root, err := os.OpenRoot(f.root)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Rename(filepath.FromSlash(from), filepath.FromSlash(to)); err != nil {
		return err
	}
	f.log.Info("renamed", "from", from, "to", to)
	if isSong(from) && isSong(to) {
		if err := moveLyrics(root, from, to); err != nil {
			f.log.Warn("lyrics not moved", "from", from, "error", err)
		}
	}
	return nil
}

// moveLyrics moves the LRC file of a moved song. It stays when another song
// still uses it or the new place has one.
func moveLyrics(root *os.Root, from, to string) error {
	old, next := lyricsPath(from), lyricsPath(to)
	found, err := fs.ReadDir(root.FS(), path.Dir(from))
	if err != nil {
		return err
	}
	for _, d := range found {
		other := path.Join(path.Dir(from), d.Name())
		if other != to && isSong(other) && lyricsPath(other) == old {
			return nil
		}
	}
	if _, err := root.Lstat(filepath.FromSlash(next)); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	err = root.Rename(filepath.FromSlash(old), filepath.FromSlash(next))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// changeable tells whether p is a path a client may rename or remove.
func changeable(p string) bool {
	return visible(p) && p != domain.PlaylistFile
}
