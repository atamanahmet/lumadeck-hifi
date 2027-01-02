package mpv

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/atamanahmet/lumadeck-hifi/internal/sockfile"
)

// Args returns the mpv command line for the config. The audio is float because
// mpv rounds the volume of integer audio to steps of 1/256, which merges the low
// levels.
func Args(cfg Config) []string {
	args := []string{
		"--idle=yes",
		"--no-video",
		"--no-terminal",
		"--input-ipc-server=" + cfg.Socket,
		"--cdda-device=" + cfg.CDDADevice,
		"--cache=yes",
		"--volume=" + strconv.FormatFloat(softVolume(cfg.Volume, rangeOf(cfg)), 'f', -1, 64),
		"--volume-max=100",
		"--audio-format=float",
	}
	if cfg.CacheBytes > 0 {
		args = append(args, "--demuxer-max-bytes="+strconv.FormatInt(cfg.CacheBytes, 10))
	}
	if cfg.AudioDevice != "" {
		args = append(args, "--audio-device="+cfg.AudioDevice)
	}
	return args
}

// Prepare makes the socket path free and returns the program and the arguments
// that run mpv.
func Prepare(cfg Config) (string, []string, error) {
	if cfg.Binary == "" {
		cfg.Binary = "mpv"
	}
	if err := os.MkdirAll(filepath.Dir(cfg.Socket), 0o700); err != nil {
		return "", nil, fmt.Errorf("mpv socket folder: %w", err)
	}
	if err := sockfile.RemoveStale(cfg.Socket); err != nil {
		return "", nil, fmt.Errorf("mpv socket: %w", err)
	}
	path, err := exec.LookPath(cfg.Binary)
	if err != nil {
		return "", nil, err
	}
	return path, append([]string{cfg.Binary}, Args(cfg)...), nil
}
