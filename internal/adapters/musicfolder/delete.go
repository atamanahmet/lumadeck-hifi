package musicfolder

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// Delete removes songs, pictures, and folders with everything in them. Nothing is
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
		f.log.Info("deleted", "path", p)
	}
	return nil
}

// deletable allows a folder, a song or a picture inside the root. The root itself,
// hidden names and symbolic links are refused.
func deletable(root *os.Root, p string) bool {
	if !fs.ValidPath(p) || p == "." || strings.HasPrefix(p, ".") || strings.Contains(p, "/.") {
		return false
	}
	fi, err := root.Lstat(filepath.FromSlash(p))
	if err != nil {
		return false
	}
	if fi.IsDir() {
		return true
	}
	switch strings.ToLower(filepath.Ext(p)) {
	case ".flac", ".jpg", ".jpeg", ".png":
		return fi.Mode().IsRegular()
	}
	return false
}
