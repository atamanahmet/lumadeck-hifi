package filestate

import (
	"encoding/json"
	"os"

	"github.com/atamanahmet/lumadeck-hifi/internal/atomicfile"
	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

// Loudness keeps the volume range in a file.
type Loudness struct {
	path string
}

type loudnessData struct {
	MinDB int `json:"min_db"`
	MaxDB int `json:"max_db"`
}

// NewLoudness returns a store that uses the file at path.
func NewLoudness(path string) *Loudness {
	return &Loudness{path: path}
}

// Load returns the saved range, or the default when the file is missing or broken.
func (l *Loudness) Load() domain.VolumeRange {
	b, err := os.ReadFile(l.path)
	var d loudnessData
	if err != nil || json.Unmarshal(b, &d) != nil {
		return domain.DefaultVolumeRange
	}
	r := domain.VolumeRange{MinDB: d.MinDB, MaxDB: d.MaxDB}
	if r.Validate() != nil {
		return domain.DefaultVolumeRange
	}
	return r
}

// Save writes the range.
func (l *Loudness) Save(r domain.VolumeRange) error {
	b, err := json.Marshal(loudnessData{MinDB: r.MinDB, MaxDB: r.MaxDB})
	if err != nil {
		return err
	}
	return atomicfile.Write(l.path, b)
}
