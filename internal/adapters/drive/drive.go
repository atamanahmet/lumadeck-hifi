// Package drive owns the path of the CD drive. It reads the disc table of
// contents with cdparanoia and ejects with eject. No other package holds the path.
package drive

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

const sectorsPerSecond = 75

// Runner runs a command and returns its output.
type Runner func(ctx context.Context, name string, args ...string) (stdout, stderr []byte, err error)

// Drive implements app.Drive for one drive path.
type Drive struct {
	path string
	run  Runner
	stat func(string) error
}

// New returns a drive for the path. A nil run executes real commands.
func New(path string, run Runner) *Drive {
	if run == nil {
		run = execRunner
	}
	return &Drive{
		path: path,
		run:  run,
		stat: func(p string) error { _, err := os.Stat(p); return err },
	}
}

// Path returns the device path. Only the wiring code uses it, to start mpv with it.
func (d *Drive) Path() string {
	return d.path
}

// Disc reads the table of contents of the disc.
func (d *Drive) Disc(ctx context.Context) (domain.Disc, error) {
	if err := d.stat(d.path); err != nil {
		return domain.Disc{}, fmt.Errorf("%s: %w", d.path, domain.ErrDriveLost)
	}
	stdout, stderr, err := d.run(ctx, "cdparanoia", "-Q", "-d", d.path)
	out := string(stdout) + string(stderr)
	if tracks, id, perr := ParseTOC(out); perr == nil {
		return domain.Disc{ID: id, Tracks: tracks}, nil
	}
	return domain.Disc{}, d.classify(ctx, err, out)
}

// Eject opens the tray.
func (d *Drive) Eject(ctx context.Context) error {
	if err := d.stat(d.path); err != nil {
		return fmt.Errorf("%s: %w", d.path, domain.ErrDriveLost)
	}
	_, stderr, err := d.run(ctx, "eject", d.path)
	if err == nil {
		return nil
	}
	return d.classify(ctx, err, string(stderr))
}

func (d *Drive) classify(ctx context.Context, err error, out string) error {
	if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("drive timed out: %w", domain.ErrDriveNotAnswering)
	}
	low := strings.ToLower(out)
	switch {
	case strings.Contains(low, "no medium"),
		strings.Contains(low, "no disc"),
		strings.Contains(low, "unable to read table of contents"),
		strings.Contains(low, "no audio tracks"):
		return fmt.Errorf("no audio disc: %w", domain.ErrNoDisc)
	case strings.Contains(low, "no such file"),
		strings.Contains(low, "no such device"):
		return fmt.Errorf("drive gone: %w", domain.ErrDriveLost)
	}
	if err != nil {
		return fmt.Errorf("drive command failed (%v): %w", err, domain.ErrDriveNotAnswering)
	}
	return fmt.Errorf("unreadable table of contents: %w", domain.ErrDriveNotAnswering)
}

var tocLine = regexp.MustCompile(`^\s*(\d+)\.\s+(\d+)\s+\[[^\]]*\]\s+(\d+)\s+\[`)

// ParseTOC reads the table printed by cdparanoia -Q. It returns the tracks and
// a disc id made from the table. The table lists audio tracks only, so it can
// start above 1. The returned tracks are numbered from 1.
func ParseTOC(out string) ([]domain.Track, string, error) {
	var tracks []domain.Track
	first := 0
	h := sha1.New()
	for _, line := range strings.Split(out, "\n") {
		m := tocLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		length, _ := strconv.ParseInt(m[2], 10, 64)
		begin, _ := strconv.ParseInt(m[3], 10, 64)
		if len(tracks) == 0 {
			first = n
		}
		if n != first+len(tracks) || length <= 0 {
			return nil, "", errors.New("table of contents is not in order")
		}
		tracks = append(tracks, domain.Track{
			Number:  len(tracks) + 1,
			Length:  time.Duration(length) * time.Second / sectorsPerSecond,
			Start:   begin,
			Sectors: length,
		})
		fmt.Fprintf(h, "%d:%d;", begin, length)
	}
	if len(tracks) == 0 {
		return nil, "", errors.New("no tracks in table of contents")
	}
	return tracks, hex.EncodeToString(h.Sum(nil)[:8]), nil
}

func execRunner(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 2 * time.Second
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	return out.Bytes(), errb.Bytes(), err
}
