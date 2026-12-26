// Package udev tells when a disc is inserted or the tray is opened. It reads
// the events of udevadm monitor, so nothing polls the drive.
package udev

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Monitor watches the block device behind one drive path.
type Monitor struct {
	path    string
	resolve func(string) (string, error)
}

// New returns a monitor for the drive path. The path is resolved on every
// event, because the device name can change when the drive is replugged.
func New(path string) *Monitor {
	return &Monitor{path: path, resolve: filepath.EvalSymlinks}
}

// Run starts udevadm and sends on changed when the media of the drive changes.
// A send is dropped when one is already waiting. It returns nil when ctx ends
// and an error when udevadm stops by itself. It does not start udevadm again.
func (m *Monitor) Run(ctx context.Context, changed chan<- struct{}) error {
	cmd := exec.CommandContext(ctx, "udevadm", "monitor", "--udev", "--subsystem-match=block", "--property")
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("udevadm: %w", err)
	}
	m.scan(out, changed)
	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil
	}
	return errors.Join(errors.New("udevadm monitor ended"), err)
}

func (m *Monitor) scan(r io.Reader, changed chan<- struct{}) {
	props := map[string]string{}
	flush := func() {
		if m.isMediaChange(props) {
			select {
			case changed <- struct{}{}:
			default:
			}
		}
		clear(props)
	}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.TrimSpace(line) == "":
			flush()
		case strings.HasPrefix(line, "UDEV") || strings.HasPrefix(line, "KERNEL"):
			flush()
		default:
			if k, v, ok := strings.Cut(line, "="); ok {
				props[k] = v
			}
		}
	}
	flush()
}

func (m *Monitor) isMediaChange(props map[string]string) bool {
	if props["ACTION"] != "change" || (props["DISK_MEDIA_CHANGE"] != "1" && props["DISK_EJECT_REQUEST"] != "1") {
		return false
	}
	dev, err := m.resolve(m.path)
	return err == nil && props["DEVNAME"] == dev
}
