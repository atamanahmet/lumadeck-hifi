package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/atamanahmet/lumadeck-hifi/internal/client"
	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

func lyricsArgs(params []string) (any, error) {
	if len(params) != 1 {
		return nil, errors.New("give one path")
	}
	return protocol.LyricsArgs{Path: params[0]}, nil
}

// maxFailures in a row mean that the network or the lyrics service is down.
const maxFailures = 5

func renderLyrics(w io.Writer, raw json.RawMessage) error {
	var data protocol.LyricsData
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	if len(data.Lines) == 0 {
		_, err := fmt.Fprintln(w, "no lyrics")
		return err
	}
	for _, line := range data.Lines {
		if _, err := fmt.Fprintf(w, "%s  %s\n", clock(line.MS), line.Text); err != nil {
			return err
		}
	}
	return nil
}

// allLyrics asks for every song, one at a time, and goes on after a failed one.
// It stops after maxFailures in a row. A new run skips what is saved.
func allLyrics(c *client.Client, stdout io.Writer) error {
	songs, err := allSongs(c)
	if err != nil {
		return err
	}
	found, inARow := 0, 0
	var failed []string
	for i, raw := range songs {
		var song protocol.SongData
		if err := json.Unmarshal(raw, &song); err != nil {
			return err
		}
		var data protocol.LyricsData
		if err := c.Call("lyrics.get", protocol.LyricsArgs{Path: song.Path}, &data); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", song.Path, err))
			if _, err := fmt.Fprintf(stdout, "%d/%d failed  %s\n", i+1, len(songs), song.Path); err != nil {
				return err
			}
			if inARow++; inARow == maxFailures {
				break
			}
			continue
		}
		inARow = 0
		if len(data.Lines) > 0 {
			found++
		}
		if _, err := fmt.Fprintf(stdout, "%d/%d %d lines  %s\n", i+1, len(songs), len(data.Lines), song.Path); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(stdout, "lyrics for %d of %d songs\n", found, len(songs)); err != nil {
		return err
	}
	if len(failed) == 0 {
		return nil
	}
	if inARow == maxFailures {
		return fmt.Errorf("stopped after %d failures in a row:\n%s", maxFailures, strings.Join(failed, "\n"))
	}
	return fmt.Errorf("%d songs failed, run again to retry them:\n%s", len(failed), strings.Join(failed, "\n"))
}
