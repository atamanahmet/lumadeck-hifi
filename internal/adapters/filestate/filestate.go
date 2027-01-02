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
	Volume    int `json:"volume"`
	VolumeMax int `json:"volume_max"`
}

// New returns a store that uses the file at path.
func New(path string) *Store {
	return &Store{path: path}
}

// Load returns the saved volume and the highest allowed one. A missing or broken
// value gives DefaultVolume and no limit.
func (s *Store) Load() (int, int) {
	d := fileData{Volume: DefaultVolume}
	b, err := os.ReadFile(s.path)
	if err != nil || json.Unmarshal(b, &d) != nil || d.Volume < 0 || d.Volume > domain.MaxVolume {
		d.Volume = DefaultVolume
	}
	if d.VolumeMax < 1 || d.VolumeMax > domain.MaxVolume {
		d.VolumeMax = domain.MaxVolume
	}
	return min(d.Volume, d.VolumeMax), d.VolumeMax
}

// Save writes both. The write is atomic: a crash leaves the old file or the new one.
func (s *Store) Save(level, highest int) error {
	b, err := json.Marshal(fileData{Volume: level, VolumeMax: highest})
	if err != nil {
		return err
	}
	return atomicfile.Write(s.path, b)
}
