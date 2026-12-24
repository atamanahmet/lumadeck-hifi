// Package filestate keeps the service's own state, the last volume, in a JSON file.
package filestate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// DefaultVolume is used when there is no usable state file.
const DefaultVolume = 80

// Store implements app.VolumeStore with a file.
type Store struct {
	path string
}

type fileData struct {
	Volume int `json:"volume"`
}

// New returns a store that uses the file at path.
func New(path string) *Store {
	return &Store{path: path}
}

// Load returns the saved volume, or DefaultVolume when the file is missing or broken.
func (s *Store) Load() int {
	b, err := os.ReadFile(s.path)
	if err != nil {
		return DefaultVolume
	}
	var d fileData
	if json.Unmarshal(b, &d) != nil || d.Volume < 0 || d.Volume > domain.MaxVolume {
		return DefaultVolume
	}
	return d.Volume
}

// Save writes the volume. The write is atomic: a crash leaves the old file or the new one.
func (s *Store) Save(level int) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(fileData{Volume: level})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".state-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("write state: %w", errFirst(werr, cerr))
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

func errFirst(a, b error) error {
	if a != nil {
		return a
	}
	return b
}
