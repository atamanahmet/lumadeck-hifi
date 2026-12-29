// Package config reads the player service settings from a JSON file.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
)

const (
	defaultAudioDevice    = "alsa/plughw:CARD=sndrpihifiberry"
	defaultCacheBytes     = 20 << 20
	defaultMaxConnections = 8
	byIDPrefix            = "/dev/disk/by-id/"
)

var rawKernelName = regexp.MustCompile(`^/dev/(sr|scd)\d+$`)

// Config holds the settings of the service.
type Config struct {
	DriveDevice    string
	SocketPath     string
	MPVSocket      string
	MPVBinary      string
	AudioDevice    string
	CacheBytes     int64
	MaxConnections int
	MetadataLookup bool
	MusicDir       string
	StatePath      string
}

type file struct {
	DriveDevice    string `json:"drive_device"`
	SocketPath     string `json:"socket_path"`
	MPVSocket      string `json:"mpv_socket"`
	MPVBinary      string `json:"mpv_binary"`
	AudioDevice    string `json:"audio_device"`
	CacheBytes     *int64 `json:"cache_bytes"`
	MaxConnections *int   `json:"max_connections"`
	MetadataLookup *bool  `json:"metadata_lookup"`
	Music          string `json:"music"`
}

// DefaultPath returns the config file path: $XDG_CONFIG_HOME or ~/.config, then lumadeck/player.json.
func DefaultPath(env func(string) string, home string) string {
	return filepath.Join(dirOr(env("XDG_CONFIG_HOME"), filepath.Join(home, ".config")), "lumadeck", "player.json")
}

// Load reads and checks the config file.
func Load(path string, env func(string) string, home string) (Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("config file %s not found, create it with at least drive_device", path)
	}
	if err != nil {
		return Config{}, err
	}
	return Parse(data, env, home)
}

// Parse checks the config text and fills in defaults. Unknown keys are an error.
func Parse(data []byte, env func(string) string, home string) (Config, error) {
	var f file
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return Config{}, fmt.Errorf("config is not valid: %w", err)
	}
	if err := checkDevice(f.DriveDevice); err != nil {
		return Config{}, err
	}
	c := Config{
		DriveDevice: f.DriveDevice,
		SocketPath:  f.SocketPath,
		MPVSocket:   f.MPVSocket,
		MPVBinary:   f.MPVBinary,
		AudioDevice: f.AudioDevice,
		StatePath:   filepath.Join(dirOr(env("XDG_STATE_HOME"), filepath.Join(home, ".local", "state")), "lumadeck", "state.json"),
	}
	if err := c.fillSockets(env("XDG_RUNTIME_DIR")); err != nil {
		return Config{}, err
	}
	if c.MPVBinary == "" {
		c.MPVBinary = "mpv"
	}
	if c.AudioDevice == "" {
		c.AudioDevice = defaultAudioDevice
	}
	c.CacheBytes = defaultCacheBytes
	if f.CacheBytes != nil {
		if *f.CacheBytes <= 0 {
			return Config{}, errors.New("cache_bytes must be greater than 0")
		}
		c.CacheBytes = *f.CacheBytes
	}
	c.MaxConnections = defaultMaxConnections
	if f.MaxConnections != nil {
		if *f.MaxConnections <= 0 {
			return Config{}, errors.New("max_connections must be greater than 0")
		}
		c.MaxConnections = *f.MaxConnections
	}
	c.MetadataLookup = f.MetadataLookup == nil || *f.MetadataLookup
	if f.Music != "" && !path.IsAbs(f.Music) {
		return Config{}, errors.New("music must be a full path")
	}
	c.MusicDir = dirOr(f.Music, filepath.Join(home, "Music"))
	return c, nil
}

func (c *Config) fillSockets(runtimeDir string) error {
	if c.SocketPath != "" && c.MPVSocket != "" {
		return nil
	}
	if runtimeDir == "" {
		return errors.New("XDG_RUNTIME_DIR is not set, set socket_path and mpv_socket in the config")
	}
	dir := filepath.Join(runtimeDir, "lumadeck")
	if c.SocketPath == "" {
		c.SocketPath = filepath.Join(dir, "player.sock")
	}
	if c.MPVSocket == "" {
		c.MPVSocket = filepath.Join(dir, "mpv.sock")
	}
	return nil
}

func checkDevice(dev string) error {
	switch {
	case dev == "":
		return fmt.Errorf("drive_device is required, use a link from ls -l %s", byIDPrefix)
	case rawKernelName.MatchString(dev):
		return fmt.Errorf("drive_device %s is a kernel name that changes when the drive reconnects, use a link from %s", dev, byIDPrefix)
	case path.Clean(dev) != dev || path.Dir(dev)+"/" != byIDPrefix:
		return fmt.Errorf("drive_device must be a link under %s", byIDPrefix)
	}
	return nil
}

func dirOr(dir, fallback string) string {
	if dir != "" {
		return dir
	}
	return fallback
}
