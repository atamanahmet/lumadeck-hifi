package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const device = "/dev/disk/by-id/usb-TEST-0:0"

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestParseFillsDefaultsFromTheRuntimeAndHomeFolders(t *testing.T) {
	c, err := Parse([]byte(`{"drive_device":"`+device+`"}`), env(map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}), "/home/fox")

	if err != nil {
		t.Fatalf("Parse error = %v, want nil", err)
	}
	checks := map[string][2]string{
		"drive":      {c.DriveDevice, device},
		"socket":     {filepath.ToSlash(c.SocketPath), "/run/user/1000/lumadeck/player.sock"},
		"mpv socket": {filepath.ToSlash(c.MPVSocket), "/run/user/1000/lumadeck/mpv.sock"},
		"state":      {filepath.ToSlash(c.StatePath), "/home/fox/.local/state/lumadeck/state.json"},
		"mpv binary": {c.MPVBinary, "mpv"},
		"audio":      {c.AudioDevice, "alsa/plughw:CARD=sndrpihifiberry"},
	}
	for name, v := range checks {
		if v[0] != v[1] {
			t.Errorf("%s = %q, want %q", name, v[0], v[1])
		}
	}
	if c.CacheBytes != 20<<20 || c.MaxConnections != 8 {
		t.Errorf("cache %d connections %d, want 20 MiB and 8", c.CacheBytes, c.MaxConnections)
	}
	if !c.MetadataLookup {
		t.Error("metadata lookup = false, want true by default")
	}
}

func TestParseUsesTheCurrentDriveLinkUnlessOneIsGiven(t *testing.T) {
	e := env(map[string]string{"XDG_RUNTIME_DIR": "/r"})
	for in, want := range map[string]string{
		`{}`:                                "/dev/cdrom",
		`{"drive_device":""}`:               "/dev/cdrom",
		`{"drive_device":"/dev/my-drive"}`:  "/dev/my-drive",
		`{"drive_device":"` + device + `"}`: device,
	} {
		c, err := Parse([]byte(in), e, "/h")

		if err != nil || c.DriveDevice != want {
			t.Errorf("Parse(%s) = drive %q, %v, want %q, nil", in, c.DriveDevice, err, want)
		}
	}
}

func TestParseTurnsMetadataLookupOff(t *testing.T) {
	in := `{"drive_device":"` + device + `","metadata_lookup":false}`

	c, err := Parse([]byte(in), env(map[string]string{"XDG_RUNTIME_DIR": "/r"}), "/h")

	if err != nil || c.MetadataLookup {
		t.Errorf("Parse(%s) = lookup %v, %v, want false, nil", in, c.MetadataLookup, err)
	}
}

func TestParseKeepsGivenValues(t *testing.T) {
	in := `{"drive_device":"` + device + `","socket_path":"/s/p.sock","mpv_socket":"/s/m.sock",
		"mpv_binary":"/usr/bin/mpv","audio_device":"alsa/x","cache_bytes":5242880,"max_connections":3}`

	c, err := Parse([]byte(in), env(nil), "/home/fox")

	if err != nil {
		t.Fatalf("Parse error = %v, want nil", err)
	}
	if c.SocketPath != "/s/p.sock" || c.MPVSocket != "/s/m.sock" || c.MPVBinary != "/usr/bin/mpv" ||
		c.AudioDevice != "alsa/x" || c.CacheBytes != 5<<20 || c.MaxConnections != 3 {
		t.Errorf("config = %+v, want the given values", c)
	}
}

func TestParseHonoursXDGStateAndConfigHomes(t *testing.T) {
	e := env(map[string]string{"XDG_RUNTIME_DIR": "/r", "XDG_STATE_HOME": "/state", "XDG_CONFIG_HOME": "/cfg"})

	c, _ := Parse([]byte(`{"drive_device":"`+device+`"}`), e, "/home/fox")

	if got := filepath.ToSlash(c.StatePath); got != "/state/lumadeck/state.json" {
		t.Errorf("state path = %q, want /state/lumadeck/state.json", got)
	}
	if got := filepath.ToSlash(DefaultPath(e, "/home/fox")); got != "/cfg/lumadeck/player.json" {
		t.Errorf("config path = %q, want /cfg/lumadeck/player.json", got)
	}
	if got := filepath.ToSlash(DefaultPath(env(nil), "/home/fox")); got != "/home/fox/.config/lumadeck/player.json" {
		t.Errorf("default config path = %q", got)
	}
}

func TestParseRejectsBadConfigs(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"sr0", `{"drive_device":"/dev/sr0"}`, "kernel name"},
		{"sr1", `{"drive_device":"/dev/sr1"}`, "kernel name"},
		{"scd0", `{"drive_device":"/dev/scd0"}`, "kernel name"},
		{"not under dev", `{"drive_device":"/tmp/cdrom"}`, "under /dev/"},
		{"climbs out of dev", `{"drive_device":"/dev/../tmp/x"}`, "under /dev/"},
		{"only the folder", `{"drive_device":"/dev/"}`, "under /dev/"},
		{"unknown key", `{"drive_device":"` + device + `","drive_devce":"x"}`, "not valid"},
		{"not json", `drive_device`, "not valid"},
		{"zero cache", `{"drive_device":"` + device + `","cache_bytes":0}`, "cache_bytes"},
		{"zero connections", `{"drive_device":"` + device + `","max_connections":0}`, "max_connections"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse([]byte(c.in), env(map[string]string{"XDG_RUNTIME_DIR": "/r"}), "/h")

			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("Parse error = %v, want it to mention %q", err, c.want)
			}
		})
	}
}

func TestParseNeedsSocketPathsWhenThereIsNoRuntimeDir(t *testing.T) {
	_, err := Parse([]byte(`{"drive_device":"`+device+`"}`), env(nil), "/h")

	if err == nil || !strings.Contains(err.Error(), "XDG_RUNTIME_DIR") {
		t.Errorf("Parse error = %v, want it to mention XDG_RUNTIME_DIR", err)
	}
}

func TestLoadUsesDefaultsWhenTheDefaultFileIsMissing(t *testing.T) {
	home := t.TempDir()
	e := env(map[string]string{"XDG_RUNTIME_DIR": "/r"})

	c, err := Load(DefaultPath(e, home), e, home)

	if err != nil || c.DriveDevice != "/dev/cdrom" {
		t.Errorf("Load = drive %q, %v, want /dev/cdrom, nil", c.DriveDevice, err)
	}
}

func TestLoadRejectsAMissingFileThatWasAskedFor(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "none.json"), env(nil), "/h")

	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Load error = %v, want file does not exist", err)
	}
}

func TestLoadReadsTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "player.json")
	os.WriteFile(path, []byte(`{"drive_device":"`+device+`"}`), 0o600)

	c, err := Load(path, env(map[string]string{"XDG_RUNTIME_DIR": "/r"}), "/h")

	if err != nil || c.DriveDevice != device {
		t.Errorf("Load = %+v, %v, want the device", c, err)
	}
}
