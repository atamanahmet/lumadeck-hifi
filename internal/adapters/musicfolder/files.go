package musicfolder

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// Files lists one folder, "" is the music folder. Hidden names, links, the
// playlist and the lyrics of a listed song are left out.
func (f *Folder) Files(folder string) ([]domain.FileEntry, error) {
	root, err := os.OpenRoot(f.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if folder != "" && !isFolder(root, folder) {
		return nil, fmt.Errorf("%q: %w", folder, domain.ErrNoSuchFile)
	}
	found, err := fs.ReadDir(root.FS(), path.Join(".", folder))
	if err != nil {
		return nil, err
	}
	lyrics := map[string]bool{}
	for _, d := range found {
		if d.Type().IsRegular() && isSong(d.Name()) {
			lyrics[lyricsPath(d.Name())] = true
		}
	}
	var entries []domain.FileEntry
	for _, d := range found {
		name := d.Name()
		if strings.HasPrefix(name, ".") || lyrics[name] || path.Join(folder, name) == domain.PlaylistFile {
			continue
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		switch {
		case info.IsDir():
			entries = append(entries, domain.FileEntry{Name: name, Dir: true})
		case info.Mode().IsRegular():
			entries = append(entries, domain.FileEntry{Name: name, Size: info.Size()})
		}
	}
	return entries, nil
}

// Mkdir makes the folder p inside a folder that exists.
func (f *Folder) Mkdir(p string) error {
	root, err := os.OpenRoot(f.root)
	if err != nil {
		return err
	}
	defer root.Close()
	if !visible(p) || path.Dir(p) != "." && !isFolder(root, path.Dir(p)) {
		return fmt.Errorf("%q: %w", p, domain.ErrNoSuchFile)
	}
	err = root.Mkdir(filepath.FromSlash(p), 0o755)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%q: %w", p, domain.ErrNameTaken)
	}
	return err
}
