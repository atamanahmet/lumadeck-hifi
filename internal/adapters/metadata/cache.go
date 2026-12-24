package metadata

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// Cache keeps answers as small files in one directory: a JSON file per disc
// and a cover file per release. Each kind keeps at most max files, the oldest go first.
type Cache struct {
	dir string
	max int
}

type discFile struct {
	Selected string           `json:"selected"`
	Releases []domain.Release `json:"releases"`
}

// NewCache returns a cache in dir. The directory is made on the first save.
func NewCache(dir string, max int) *Cache {
	return &Cache{dir: dir, max: max}
}

// Load returns the saved releases and the chosen release id of a disc.
func (c *Cache) Load(discID string) ([]domain.Release, string, bool) {
	if !idPattern.MatchString(discID) {
		return nil, "", false
	}
	b, err := os.ReadFile(c.path(discID, ".json"))
	if err != nil {
		return nil, "", false
	}
	var f discFile
	if json.Unmarshal(b, &f) != nil || len(f.Releases) == 0 {
		return nil, "", false
	}
	return f.Releases, f.Selected, true
}

// Save stores the releases and the chosen release id of a disc.
func (c *Cache) Save(discID string, releases []domain.Release, selected string) error {
	b, err := json.Marshal(discFile{Selected: selected, Releases: releases})
	if err != nil {
		return err
	}
	return c.write(discID, ".json", b)
}

// LoadCover returns the saved cover of a release. A true result with no data
// means the release is known to have no cover.
func (c *Cache) LoadCover(release string) ([]byte, bool) {
	if !idPattern.MatchString(release) {
		return nil, false
	}
	b, err := os.ReadFile(c.path(release, ".cover"))
	if err != nil {
		return nil, false
	}
	return b, true
}

// SaveCover stores the cover of a release, or an empty file when it has none.
func (c *Cache) SaveCover(release string, data []byte) error {
	return c.write(release, ".cover", data)
}

func (c *Cache) path(key, ext string) string {
	return filepath.Join(c.dir, key+ext)
}

func (c *Cache) write(key, ext string, data []byte) error {
	if !idPattern.MatchString(key) {
		return fmt.Errorf("bad cache key %q", key)
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(c.dir, "tmp-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), c.path(key, ext)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	c.prune(ext)
	return nil
}

func (c *Cache) prune(ext string) {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	type file struct {
		name string
		mod  time.Time
	}
	var files []file
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ext) {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, file{e.Name(), info.ModTime()})
		}
	}
	if len(files) <= c.max {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	for _, f := range files[:len(files)-c.max] {
		os.Remove(filepath.Join(c.dir, f.name))
	}
}
