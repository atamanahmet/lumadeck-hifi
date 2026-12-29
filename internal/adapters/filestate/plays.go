package filestate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/atamanahmet/lumadeck-hifi/internal/atomicfile"
)

// Plays keeps the play counts by song path in a file.
type Plays struct {
	path string
}

// NewPlays returns a store that uses the file at path.
func NewPlays(path string) *Plays {
	return &Plays{path: path}
}

// Load returns the saved counts. A missing file is no counts, a broken file is
// an error so it is not written over.
func (p *Plays) Load() (map[string]int, error) {
	b, err := os.ReadFile(p.path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]int{}, nil
	}
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	if err := json.Unmarshal(b, &counts); err != nil {
		return nil, fmt.Errorf("%s: %w", p.path, err)
	}
	return counts, nil
}

// Save writes the counts.
func (p *Plays) Save(counts map[string]int) error {
	b, err := json.Marshal(counts)
	if err != nil {
		return err
	}
	return atomicfile.Write(p.path, b)
}
