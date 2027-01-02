// Package cli is the command line of lumadeckctl. It talks to the service
// through the client package and prints the answer.
package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/client"
	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
)

type command struct {
	proto  string
	usage  string
	build  func(params []string) (args any, err error)
	render func(w io.Writer, result json.RawMessage) error
}

var commands = map[string]command{
	"status":  {proto: "player.state", usage: "status", build: noParams, render: renderState},
	"play":    {proto: "player.play", usage: "play [track]", build: playArgs, render: renderState},
	"pause":   {proto: "player.pause", usage: "pause", build: noParams, render: renderState},
	"stop":    {proto: "player.stop", usage: "stop", build: noParams, render: renderState},
	"next":    {proto: "player.next", usage: "next", build: noParams, render: renderState},
	"prev":    {proto: "player.prev", usage: "prev", build: noParams, render: renderState},
	"seek":    {proto: "player.seek", usage: "seek <seconds>", build: seekArgs, render: renderState},
	"volume":  {proto: "player.volume", usage: "volume <0-100>", build: volumeArgs, render: renderState},
	"shuffle": {proto: "player.shuffle", usage: "shuffle on|off", build: shuffleArgs, render: renderState},
	"eject":   {proto: "drive.eject", usage: "eject", build: noParams, render: renderMessage("ejected")},
	"disc":    {proto: "disc.get", usage: "disc", build: noParams, render: renderDisc},
	"select":  {proto: "disc.select", usage: "select <release>", build: releaseArgs, render: renderDisc},

	"play-files":      {proto: "library.play", usage: "play-files <path>...", build: playFilesArgs, render: renderState},
	"delete":          {proto: "library.delete", usage: "delete <path>...", build: pathArgs, render: renderMessage("deleted")},
	"rename":          {proto: "library.rename", usage: "rename <folder> <name>", build: renameArgs, render: renderMessage("renamed")},
	"lyrics":          {proto: "lyrics.get", usage: "lyrics <path>", build: lyricsArgs, render: renderLyrics},
	"playlist":        {proto: "playlist.get", usage: "playlist", build: noParams, render: renderPlaylist},
	"playlist-add":    {proto: "playlist.add", usage: "playlist-add <path>...", build: pathArgs, render: renderPlaylist},
	"playlist-remove": {proto: "playlist.remove", usage: "playlist-remove <path>...", build: pathArgs, render: renderPlaylist},
}

var order = []string{"status", "play", "pause", "stop", "next", "prev", "seek", "volume", "shuffle", "eject", "disc", "select", "cover", "songs", "lyrics", "lyrics-all", "play-files", "delete", "rename", "playlist", "playlist-add", "playlist-remove", "watch"}

// Run runs lumadeckctl with the given arguments and returns the exit code.
// It exits 0 on success, 1 when the service answers with an error or cannot be
// reached, and 2 for wrong usage.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("lumadeckctl", flag.ContinueOnError)
	fs.SetOutput(stderr)
	socket := fs.String("socket", "", "socket path, default $LUMADECK_SOCKET or $XDG_RUNTIME_DIR/lumadeck/player.sock")
	asJSON := fs.Bool("json", false, "print the raw JSON from the service")
	timeout := fs.Duration("timeout", 60*time.Second, "time limit for one command")
	yes := fs.Bool("yes", false, "delete without asking")
	fs.Usage = func() { usage(stderr) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	rest := fs.Args()
	if len(rest) == 0 {
		usage(stderr)
		return exitUsage
	}
	name, params := rest[0], rest[1:]

	var run func(c *client.Client) error
	if name == "watch" {
		if len(params) != 0 {
			return usageError(stderr, "watch")
		}
		run = func(c *client.Client) error { return watch(c, stdout, *asJSON) }
	} else if name == "songs" {
		if len(params) != 0 {
			return usageError(stderr, "songs")
		}
		run = func(c *client.Client) error { return listSongs(c, stdout, *asJSON) }
	} else if name == "lyrics-all" {
		if len(params) != 0 {
			return usageError(stderr, "lyrics-all")
		}
		run = func(c *client.Client) error { return allLyrics(c, stdout) }
	} else if name == "cover" {
		if len(params) != 1 {
			return usageError(stderr, "cover <file>")
		}
		run = func(c *client.Client) error { return saveCover(c, params[0], stdout, *asJSON) }
	} else {
		cmd, ok := commands[name]
		if !ok {
			fmt.Fprintf(stderr, "unknown command %q\n", name)
			usage(stderr)
			return exitUsage
		}
		cmdArgs, err := cmd.build(params)
		if err != nil {
			return usageError(stderr, cmd.usage+": "+err.Error())
		}
		if name == "delete" && !*yes && !confirmDelete(params, stdin, stderr) {
			fmt.Fprintln(stderr, "nothing deleted")
			return exitFailure
		}
		run = func(c *client.Client) error { return call(c, cmd, cmdArgs, stdout, *asJSON) }
	}

	path, err := socketPath(*socket, getenv)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return exitUsage
	}
	c, err := client.Dial(path, *timeout)
	if err != nil {
		fmt.Fprintf(stderr, "error: cannot connect to %s: %v\nIs lumadeckd running?\n", path, err)
		return exitFailure
	}
	defer c.Close()
	if err := run(c); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return exitFailure
	}
	return exitOK
}

func call(c *client.Client, cmd command, args any, stdout io.Writer, asJSON bool) error {
	var raw json.RawMessage
	if err := c.Call(cmd.proto, args, &raw); err != nil {
		return err
	}
	if asJSON {
		_, err := fmt.Fprintln(stdout, string(raw))
		return err
	}
	return cmd.render(stdout, raw)
}

func saveCover(c *client.Client, path string, stdout io.Writer, asJSON bool) error {
	var raw json.RawMessage
	if err := c.Call("disc.cover", nil, &raw); err != nil {
		return err
	}
	if asJSON {
		_, err := fmt.Fprintln(stdout, string(raw))
		return err
	}
	var cover protocol.CoverData
	if err := json.Unmarshal(raw, &cover); err != nil {
		return fmt.Errorf("unexpected cover: %w", err)
	}
	if err := os.WriteFile(path, cover.Data, 0o644); err != nil {
		return err
	}
	_, err := fmt.Fprintf(stdout, "saved %s, %d bytes, to %s\n", cover.Mime, len(cover.Data), path)
	return err
}

func watch(c *client.Client, stdout io.Writer, asJSON bool) error {
	if err := c.Call("subscribe", nil, nil); err != nil {
		return err
	}
	for {
		m, raw, err := c.Next()
		if err != nil {
			return err
		}
		if !m.IsEvent() {
			continue
		}
		if asJSON {
			fmt.Fprintln(stdout, string(raw))
			continue
		}
		if err := renderEvent(stdout, m); err != nil {
			return err
		}
	}
}

func socketPath(flagValue string, getenv func(string) string) (string, error) {
	switch {
	case flagValue != "":
		return flagValue, nil
	case getenv("LUMADECK_SOCKET") != "":
		return getenv("LUMADECK_SOCKET"), nil
	case getenv("XDG_RUNTIME_DIR") != "":
		return filepath.Join(getenv("XDG_RUNTIME_DIR"), "lumadeck", "player.sock"), nil
	}
	return "", errors.New("no socket path: use -socket, or set LUMADECK_SOCKET or XDG_RUNTIME_DIR")
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: lumadeckctl [-socket path] [-json] [-timeout 60s] [-yes] <command>")
	fmt.Fprintln(w, "commands:")
	for _, n := range order {
		if n == "cover" {
			fmt.Fprintln(w, "  cover <file>     save the cover image of the disc to a file")
			continue
		}
		if n == "songs" {
			fmt.Fprintln(w, "  songs            list all songs with play counts and lengths")
			continue
		}
		if n == "lyrics-all" {
			fmt.Fprintln(w, "  lyrics-all       fetch and save the lyrics of every song")
			continue
		}
		if n == "watch" {
			fmt.Fprintln(w, "  watch            print events until interrupted")
			continue
		}
		fmt.Fprintf(w, "  %s\n", commands[n].usage)
	}
}

func usageError(w io.Writer, msg string) int {
	fmt.Fprintln(w, "usage error:", msg)
	return exitUsage
}

func noParams(params []string) (any, error) {
	if len(params) != 0 {
		return nil, errors.New("this command takes no arguments")
	}
	return nil, nil
}

func playArgs(params []string) (any, error) {
	switch len(params) {
	case 0:
		return nil, nil
	case 1:
		n, err := strconv.Atoi(params[0])
		if err != nil || n < 1 {
			return nil, fmt.Errorf("track must be a number from 1")
		}
		return protocol.PlayArgs{Track: &n}, nil
	}
	return nil, errors.New("too many arguments")
}

func seekArgs(params []string) (any, error) {
	if len(params) != 1 {
		return nil, errors.New("one position in seconds is needed")
	}
	n, err := strconv.ParseUint(params[0], 10, 32)
	if err != nil {
		return nil, errors.New("position must be whole seconds from 0")
	}
	ms := int64(n) * 1000
	return protocol.SeekArgs{PositionMS: &ms}, nil
}

func volumeArgs(params []string) (any, error) {
	if len(params) != 1 {
		return nil, errors.New("one level from 0 to 100 is needed")
	}
	n, err := strconv.Atoi(params[0])
	if err != nil || n < 0 || n > 100 {
		return nil, errors.New("level must be a number from 0 to 100")
	}
	return protocol.VolumeArgs{Level: &n}, nil
}

func releaseArgs(params []string) (any, error) {
	if len(params) != 1 {
		return nil, errors.New("one release id is needed")
	}
	return protocol.SelectArgs{Release: &params[0]}, nil
}

func shuffleArgs(params []string) (any, error) {
	if len(params) == 1 {
		switch strings.ToLower(params[0]) {
		case "on":
			on := true
			return protocol.ShuffleArgs{Enabled: &on}, nil
		case "off":
			off := false
			return protocol.ShuffleArgs{Enabled: &off}, nil
		}
	}
	return nil, errors.New("say on or off")
}
