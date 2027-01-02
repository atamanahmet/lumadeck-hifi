package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/atamanahmet/lumadeck-hifi/internal/client"
	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

// songPageTries is how often the list is started again when it changes while it is read.
const songPageTries = 3

type songPage struct {
	Songs    []json.RawMessage `json:"songs"`
	Total    int               `json:"total"`
	Revision int64             `json:"revision"`
}

// listSongs prints every song, reading page after page.
func listSongs(c *client.Client, stdout io.Writer, asJSON bool) error {
	songs, err := allSongs(c)
	if err != nil {
		return err
	}
	if asJSON {
		return json.NewEncoder(stdout).Encode(songs)
	}
	for _, raw := range songs {
		var s protocol.SongData
		if err := json.Unmarshal(raw, &s); err != nil {
			return fmt.Errorf("unexpected song: %w", err)
		}
		length := "-"
		if s.LengthMS != nil {
			length = clock(*s.LengthMS)
		}
		if _, err := fmt.Fprintf(stdout, "%4d  %s  %s\n", s.Plays, length, s.Path); err != nil {
			return err
		}
	}
	return nil
}

func allSongs(c *client.Client) ([]json.RawMessage, error) {
	for range songPageTries {
		songs, complete, err := songPages(c)
		if err != nil || complete {
			return songs, err
		}
	}
	return nil, errors.New("the library keeps changing, try again")
}

// songPages reads the list once. It is not complete when the library changed meanwhile.
func songPages(c *client.Client) ([]json.RawMessage, bool, error) {
	songs := []json.RawMessage{}
	var revision int64
	for {
		var page songPage
		if err := c.Call("library.songs", protocol.SongsArgs{Offset: len(songs)}, &page); err != nil {
			return nil, false, err
		}
		if len(songs) == 0 {
			revision = page.Revision
		}
		if page.Revision != revision {
			return nil, false, nil
		}
		songs = append(songs, page.Songs...)
		if len(songs) >= page.Total || len(page.Songs) == 0 {
			return songs, len(songs) >= page.Total, nil
		}
	}
}

// confirmDelete asks before files are removed. Only y or yes agrees.
func confirmDelete(paths []string, stdin io.Reader, stderr io.Writer) bool {
	for _, p := range paths {
		fmt.Fprintf(stderr, "  %s\n", p)
	}
	fmt.Fprint(stderr, "Delete from the SD card? Folders go with everything in them. This cannot be undone. [y/N] ")
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes"
}

func pathList(params []string) ([]string, error) {
	if len(params) == 0 || len(params) > protocol.MaxPaths {
		return nil, fmt.Errorf("give 1 to %d paths", protocol.MaxPaths)
	}
	return params, nil
}

func pathArgs(params []string) (any, error) {
	paths, err := pathList(params)
	return protocol.PathsArgs{Paths: paths}, err
}

func renameArgs(params []string) (any, error) {
	if len(params) != 2 {
		return nil, errors.New("give the folder and its new name")
	}
	return protocol.RenameArgs{Path: params[0], Name: params[1]}, nil
}

func playFilesArgs(params []string) (any, error) {
	paths, err := pathList(params)
	return protocol.PlayFilesArgs{Paths: paths}, err
}

func renderPlaylist(w io.Writer, raw json.RawMessage) error {
	var d protocol.PlaylistData
	if err := json.Unmarshal(raw, &d); err != nil {
		return fmt.Errorf("unexpected playlist: %w", err)
	}
	for _, p := range d.Paths {
		if _, err := fmt.Fprintln(w, p); err != nil {
			return err
		}
	}
	return nil
}
