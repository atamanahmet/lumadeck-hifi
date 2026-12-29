// Package m3u keeps a list of song paths in an m3u file, one path per line.
package m3u

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/atamanahmet/lumadeck-hifi/internal/atomicfile"
)

// maxSize is far above the playlist limit, it stops a wrong file from filling memory.
const maxSize = 1 << 20

// File is one m3u file.
type File struct {
	path string
}

// New returns the list kept at path.
func New(path string) *File {
	return &File{path: path}
}

// Load returns the paths. A missing file is an empty list. Empty lines and
// #EXT lines are skipped.
func (f *File) Load() ([]string, error) {
	file, err := os.Open(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	b, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxSize {
		return nil, errors.New("playlist file is too large")
	}
	var paths []string
	for line := range strings.Lines(strings.TrimPrefix(string(b), "\uFEFF")) {
		line = strings.TrimRight(line, "\r\n")
		if line != "" && !strings.HasPrefix(line, "#EXT") {
			paths = append(paths, line)
		}
	}
	return paths, nil
}

// Save replaces the list.
func (f *File) Save(paths []string) error {
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(p + "\n")
	}
	return atomicfile.Write(f.path, []byte(b.String()))
}
