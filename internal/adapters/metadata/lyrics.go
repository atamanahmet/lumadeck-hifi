package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

const (
	lrclibURL     = "https://lrclib.net"
	maxLyricsBody = 1 << 20
	maxLyrics     = 64 << 10
	// lyricsGap stays under the 90 requests a minute that LRCLIB allows.
	lyricsGap = 700 * time.Millisecond
	exactWait = 5 * time.Second
	// lengthSlack is how far the lengths of a song and its lyrics may differ.
	lengthSlack = 10 * time.Second
)

type lrclibSong struct {
	Duration     float64 `json:"duration"`
	SyncedLyrics string  `json:"syncedLyrics"`
}

// NewLyricsClient returns a client for LRCLIB, with its own rate limit.
func NewLyricsClient(agent string) *Client {
	c := NewClient(agent, 0)
	c.gap, c.lrclib, c.exactWait = lyricsGap, lrclibURL, exactWait
	return c
}

// Lyrics returns the LRC text for the song, empty when LRCLIB has no timed lyrics
// near its length. Of several it takes the one closest in length. When the exact
// lookup does not answer in time, it searches.
func (c *Client) Lyrics(ctx context.Context, song domain.Song) (string, error) {
	query := url.Values{"artist_name": {song.Artist}, "track_name": {song.Title}}
	exact := url.Values{"artist_name": {song.Artist}, "track_name": {song.Title}, "album_name": {song.Album}}
	exact.Set("duration", strconv.Itoa(int(math.Round(song.Length.Seconds()))))
	var found lrclibSong
	first, cancel := context.WithTimeout(ctx, c.exactWait)
	ok, err := c.askLyrics(first, "/api/get?"+exact.Encode(), &found)
	cancel()
	if err != nil && (!errors.Is(err, domain.ErrNoNetwork) || ctx.Err() != nil) {
		return "", err
	}
	if ok && fits(found, song.Length) {
		return found.SyncedLyrics, nil
	}
	var all []lrclibSong
	if _, err := c.askLyrics(ctx, "/api/search?"+query.Encode(), &all); err != nil {
		return "", err
	}
	var best lrclibSong
	for _, candidate := range all {
		if fits(candidate, song.Length) && (best.SyncedLyrics == "" || off(candidate, song.Length) < off(best, song.Length)) {
			best = candidate
		}
	}
	return best.SyncedLyrics, nil
}

func fits(found lrclibSong, length time.Duration) bool {
	return found.SyncedLyrics != "" && len(found.SyncedLyrics) <= maxLyrics && off(found, length) <= lengthSlack
}

// off is how far the length of the lyrics is from the length of the song.
func off(found lrclibSong, length time.Duration) time.Duration {
	return (time.Duration(found.Duration*float64(time.Second)) - length).Abs()
}

// askLyrics decodes the reply into out. It reports false when there is nothing.
func (c *Client) askLyrics(ctx context.Context, path string, out any) (bool, error) {
	if err := c.wait(ctx); err != nil {
		return false, err
	}
	body, status, err := c.get(ctx, c.lrclib+path, maxLyricsBody)
	switch {
	case err != nil:
		return false, fmt.Errorf("%w: %v", domain.ErrNoNetwork, err)
	case status == http.StatusNotFound:
		return false, nil
	case status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable:
		return false, domain.ErrLyricsBusy
	case status != http.StatusOK:
		return false, fmt.Errorf("lrclib answered %d", status)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return false, fmt.Errorf("lrclib answer: %w", err)
	}
	return true, nil
}
