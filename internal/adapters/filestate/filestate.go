// Package filestate keeps the service's own state, the last volume and the play
// counts, in JSON files.
package filestate

import (
	"encoding/json"
	"os"

	"github.com/atamanahmet/lumadeck-hifi/internal/atomicfile"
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
	b, err := json.Marshal(fileData{Volume: level})
	if err != nil {
		return err
	}
	return atomicfile.Write(s.path, b)
}
