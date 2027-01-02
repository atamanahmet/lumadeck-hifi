// Package metadata finds the names and the cover of a disc on MusicBrainz and
// the Cover Art Archive, and keeps the answers in a small disk cache.
package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

const (
	musicBrainzURL = "https://musicbrainz.org"
	coverArtURL    = "https://coverartarchive.org"
	maxReleases    = 10
	maxLookupBody  = 2 << 20
	sectorOffset   = 150
	busyTries      = 8
)

var idPattern = regexp.MustCompile(`^[0-9a-zA-Z-]{1,64}$`)

// Client asks MusicBrainz and the Cover Art Archive. MusicBrainz allows one
// request per second, so Lookup waits between calls.
type Client struct {
	http     *http.Client
	agent    string
	maxCover int64
	mbURL    string
	caaURL   string
	lrclib   string
	// exactWait limits the exact lyrics lookup, so the search has time left.
	exactWait time.Duration
	gap       time.Duration

	mu   sync.Mutex
	last time.Time
}

// NewClient returns a client. The agent names the program and a contact, as
// MusicBrainz asks. Covers bigger than maxCover bytes are ignored.
func NewClient(agent string, maxCover int64) *Client {
	return &Client{
		http:     &http.Client{CheckRedirect: trustedRedirect},
		agent:    agent,
		maxCover: maxCover,
		mbURL:    musicBrainzURL,
		caaURL:   coverArtURL,
		gap:      time.Second,
	}
}

// Lookup finds the releases that match the disc table. It returns none when
// MusicBrainz does not know the disc.
func (c *Client) Lookup(ctx context.Context, d domain.Disc) ([]domain.Release, error) {
	toc, err := tocQuery(d)
	if err != nil {
		return nil, err
	}
	url := c.mbURL + "/ws/2/discid/-?cdstubs=no&fmt=json&inc=recordings+artist-credits&toc=" + toc
	body, status, err := c.musicBrainz(ctx, url)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("musicbrainz answered %d", status)
	}
	if len(body) > maxLookupBody {
		return nil, errors.New("musicbrainz answer too big")
	}
	var resp mbResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("musicbrainz answer: %w", err)
	}
	return resp.releases(len(d.Tracks)), nil
}

// musicBrainz asks once per second until the service is not busy. After the last
// try it returns domain.ErrServiceBusy.
func (c *Client) musicBrainz(ctx context.Context, url string) ([]byte, int, error) {
	for range busyTries {
		if err := c.wait(ctx); err != nil {
			return nil, 0, err
		}
		body, status, err := c.get(ctx, url, maxLookupBody)
		if err != nil || status != http.StatusServiceUnavailable {
			return body, status, err
		}
	}
	return nil, 0, domain.ErrServiceBusy
}

// Cover downloads the front cover of a release. It returns domain.ErrNoCover
// when there is none or it is too big.
func (c *Client) Cover(ctx context.Context, release string) ([]byte, error) {
	if !idPattern.MatchString(release) {
		return nil, fmt.Errorf("bad release id: %w", domain.ErrNoCover)
	}
	body, status, err := c.get(ctx, c.caaURL+"/release/"+release+"/front-500", c.maxCover)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, domain.ErrNoCover
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("cover archive answered %d", status)
	}
	if int64(len(body)) > c.maxCover || !strings.HasPrefix(http.DetectContentType(body), "image/") {
		return nil, domain.ErrNoCover
	}
	return body, nil
}

// get reads at most limit+1 bytes, so the caller can tell that the body was cut.
func (c *Client) get(ctx context.Context, url string, limit int64) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", c.agent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, 0, err
	}
	return body, resp.StatusCode, nil
}

func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := c.gap - time.Since(c.last); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	c.last = time.Now()
	return nil
}

func tocQuery(d domain.Disc) (string, error) {
	n := len(d.Tracks)
	if n == 0 {
		return "", errors.New("disc has no tracks")
	}
	last := d.Tracks[n-1]
	var b strings.Builder
	fmt.Fprintf(&b, "1+%d+%d", n, last.Start+last.Sectors+sectorOffset)
	for _, t := range d.Tracks {
		b.WriteByte('+')
		b.WriteString(strconv.FormatInt(t.Start+sectorOffset, 10))
	}
	return b.String(), nil
}

type mbResponse struct {
	Releases []mbRelease `json:"releases"`
}

type mbRelease struct {
	ID           string     `json:"id"`
	Title        string     `json:"title"`
	Date         string     `json:"date"`
	ArtistCredit []mbCredit `json:"artist-credit"`
	Media        []struct {
		Tracks []mbTrack `json:"tracks"`
	} `json:"media"`
}

type mbTrack struct {
	Title        string     `json:"title"`
	ArtistCredit []mbCredit `json:"artist-credit"`
}

type mbCredit struct {
	Name       string `json:"name"`
	JoinPhrase string `json:"joinphrase"`
}

func (r mbResponse) releases(tracks int) []domain.Release {
	var out []domain.Release
	for _, mr := range r.Releases {
		if !idPattern.MatchString(mr.ID) || mr.Title == "" {
			continue
		}
		rel := domain.Release{
			ID:     mr.ID,
			Title:  mr.Title,
			Artist: credit(mr.ArtistCredit),
			Year:   year(mr.Date),
		}
		for _, m := range mr.Media {
			if len(m.Tracks) != tracks {
				continue
			}
			for _, t := range m.Tracks {
				rel.Tracks = append(rel.Tracks, domain.ReleaseTrack{Title: t.Title, Artist: credit(t.ArtistCredit)})
			}
			break
		}
		out = append(out, rel)
		if len(out) == maxReleases {
			break
		}
	}
	return out
}

func credit(cs []mbCredit) string {
	var b strings.Builder
	for _, c := range cs {
		b.WriteString(c.Name)
		b.WriteString(c.JoinPhrase)
	}
	return b.String()
}

func year(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, err := strconv.Atoi(date[:4])
	if err != nil {
		return 0
	}
	return y
}
