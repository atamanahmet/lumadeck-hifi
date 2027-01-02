package musicfolder

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

var bookletPage = regexp.MustCompile(`(?i)^booklet-([0-9]{1,6})\.jpg$`)

// HasFolder tells whether folder is a visible folder of the music folder.
func (f *Folder) HasFolder(folder string) bool {
	root, err := os.OpenRoot(f.root)
	if err != nil {
		return false
	}
	defer root.Close()
	return isFolder(root, folder)
}

func isFolder(root *os.Root, folder string) bool {
	if !visible(folder) {
		return false
	}
	info, err := root.Lstat(filepath.FromSlash(folder))
	return err == nil && info.IsDir()
}

// SaveArt saves JPEG pictures into folder under free names. It never replaces a
// file.
func (f *Folder) SaveArt(folder string, kind domain.ArtKind, pictures [][]byte) error {
	root, err := os.OpenRoot(f.root)
	if err != nil {
		return err
	}
	defer root.Close()
	if !isFolder(root, folder) {
		return fmt.Errorf("%q: %w", folder, domain.ErrNoSuchFile)
	}
	for _, data := range pictures {
		name, err := artName(root, folder, kind)
		if err != nil {
			return err
		}
		if err := saveNew(root, path.Join(folder, name), data); err != nil {
			return err
		}
		f.log.Info("picture saved", "path", path.Join(folder, name))
	}
	return nil
}

// artName returns the next name for a picture of the kind.
func artName(root *os.Root, folder string, kind domain.ArtKind) (string, error) {
	taken := func(name string) bool {
		_, err := root.Lstat(filepath.FromSlash(path.Join(folder, name)))
		return !errors.Is(err, fs.ErrNotExist)
	}
	if kind == domain.ArtBooklet {
		entries, err := fs.ReadDir(root.FS(), folder)
		if err != nil {
			return "", err
		}
		highest := 0
		for _, e := range entries {
			if m := bookletPage.FindStringSubmatch(e.Name()); m != nil {
				n, err := strconv.Atoi(m[1])
				if err != nil {
					return "", err
				}
				highest = max(highest, n)
			}
		}
		return fmt.Sprintf("booklet-%02d.jpg", highest+1), nil
	}
	if !taken("cover.jpg") && !taken("cover.png") {
		return "cover.jpg", nil
	}
	number := 2
	for taken("art-" + strconv.Itoa(number) + ".jpg") {
		number++
	}
	return "art-" + strconv.Itoa(number) + ".jpg", nil
}

// saveNew writes data to a hidden file, then links it to target. The link fails
// when target exists.
func saveNew(root *os.Root, target string, data []byte) error {
	part, err := writePart(root, target, data)
	if err != nil {
		return err
	}
	defer root.Remove(part)
	if err := root.Link(part, filepath.FromSlash(target)); err != nil {
		return fmt.Errorf("keep file: %w", err)
	}
	return nil
}

// replaceFile writes target in one step, also over a file that is there.
func replaceFile(root *os.Root, target string, data []byte) error {
	part, err := writePart(root, target, data)
	if err != nil {
		return err
	}
	defer root.Remove(part)
	if err := root.Rename(part, filepath.FromSlash(target)); err != nil {
		return fmt.Errorf("keep file: %w", err)
	}
	return nil
}

// writePart writes data to a hidden file beside target and returns its path.
func writePart(root *os.Root, target string, data []byte) (string, error) {
	part := filepath.FromSlash(path.Join(path.Dir(target), ".new-"+rand.Text()+".part"))
	file, err := root.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", fmt.Errorf("create file: %w", err)
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		root.Remove(part)
		return "", fmt.Errorf("write file: %w", err)
	}
	return part, nil
}
