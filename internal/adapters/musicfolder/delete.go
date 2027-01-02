package musicfolder

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// Delete removes files, and folders with everything in them. Nothing is
// removed unless every path is allowed. It is safe to call while Scan runs.
func (f *Folder) Delete(paths []string) error {
	root, err := os.OpenRoot(f.root)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, p := range paths {
		if !deletable(root, p) {
			return fmt.Errorf("%q: %w", p, domain.ErrNoSuchFile)
		}
	}
	for _, p := range paths {
		if err := root.RemoveAll(filepath.FromSlash(p)); err != nil {
			return err
		}
		if isSong(p) {
			if err := root.Remove(filepath.FromSlash(lyricsPath(p))); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		f.log.Info("deleted", "path", p)
	}
	return nil
}

// deletable allows a folder or a file inside the root. The root itself, the
// playlist, hidden names and symbolic links are refused.
func deletable(root *os.Root, p string) bool {
	if !changeable(p) {
		return false
	}
	fi, err := root.Lstat(filepath.FromSlash(p))
	return err == nil && (fi.IsDir() || fi.Mode().IsRegular())
}

// visible tells whether p is a path below the root with no hidden part.
func visible(p string) bool {
	return fs.ValidPath(p) && p != "." && !strings.HasPrefix(p, ".") && !strings.Contains(p, "/.")
}
