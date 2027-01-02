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
// replaces anything.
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
	return nil
}

// changeable tells whether p is a path a client may rename or remove.
func changeable(p string) bool {
	return visible(p) && p != domain.PlaylistFile
}
